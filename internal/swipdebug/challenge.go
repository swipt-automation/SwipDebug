package swipdebug

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"path"
	"strings"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/libcoredevice"
	"github.com/swipt-automation/libcoredevice/afc"
	"github.com/swipt-automation/libcoredevice/housearrest"

	"github.com/google/uuid"
)

type challenge struct {
	bundleID string
	key      []byte
	file     containerFile
	expiry   *time.Timer
}

type containerFile struct {
	path string
	open func(ctx context.Context, device *coredevice.Device, bundleID string, use func(files *afc.Client) error) error
}

func (s *Server) challenge(ctx context.Context, bundleID string) (*challengeResult, error) {
	allowed, answered := s.answer(bundleID)
	if answered && !allowed {
		s.returnToOpener(bundleID)
		return nil, &requestError{codeDenied, E.New("access is off for ", bundleID)}
	}
	ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	identity := strings.ToUpper(uuid.NewString())
	key := make([]byte, keyLength)
	rand.Read(key)
	file, err := s.writeKey(ctx, bundleID, identity, key)
	if err != nil {
		return nil, err
	}
	s.access.Lock()
	defer s.access.Unlock()
	s.challenges[identity] = &challenge{
		bundleID: bundleID, key: key, file: file,
		expiry: time.AfterFunc(challengeLifetime, func() {
			s.access.Lock()
			expired := s.takeChallengeLocked(identity)
			s.access.Unlock()
			if expired != nil {
				s.removeKey(expired)
			}
		}),
	}
	return &challengeResult{Identity: identity}, nil
}

func (s *Server) takeChallengeLocked(identity string) *challenge {
	taken := s.challenges[identity]
	if taken != nil {
		taken.expiry.Stop()
		delete(s.challenges, identity)
	}
	return taken
}

func (s *Server) writeKey(ctx context.Context, bundleID, identity string, key []byte) (containerFile, error) {
	var refused error
	for _, file := range []containerFile{
		{path.Join("tmp", identity), housearrest.UseContainer},
		{path.Join("Documents", identity), housearrest.UseDocuments},
	} {
		err := s.useContainer(ctx, bundleID, file, func(ctx context.Context, files *afc.Client) error {
			return files.Upload(ctx, file.path, bytes.NewReader(key))
		})
		if err == nil {
			return file, nil
		}
		if !errors.Is(err, housearrest.ErrRefused) {
			return containerFile{}, err
		}
		refused = E.Errors(refused, err)
	}
	return containerFile{}, &requestError{codeUnverifiable, refused}
}

func (s *Server) removeKey(taken *challenge) {
	ctx, cancel := context.WithTimeout(s.ctx, deviceTimeout)
	defer cancel()
	err := s.useContainer(ctx, taken.bundleID, taken.file, func(ctx context.Context, files *afc.Client) error {
		return files.Remove(ctx, taken.file.path)
	})
	if err != nil {
		s.logger.Warn(E.Cause(err, "remove ", taken.file.path, " of ", taken.bundleID))
	}
}

func (s *Server) useContainer(ctx context.Context, bundleID string, file containerFile, use func(ctx context.Context, files *afc.Client) error) error {
	select {
	case s.containers <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.containers }()
	return s.options.Connection.Use(ctx, func(ctx context.Context, device *coredevice.Device) error {
		return file.open(ctx, device, bundleID, func(files *afc.Client) error { return use(ctx, files) })
	})
}
