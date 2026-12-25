package swipdebug

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"path"
	"strings"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	"github.com/swipt-automation/SwipDebug/internal/coredevice"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/afc"
	"github.com/swipt-automation/SwipDebug/internal/coredevice/housearrest"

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
	vend func(conn net.Conn, bundleID string) error
}

func (s *Server) challenge(ctx context.Context, bundleID string) (*challengeResult, error) {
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
		{path.Join("tmp", identity), housearrest.VendContainer},
		{path.Join("Documents", identity), housearrest.VendDocuments},
	} {
		err := s.useContainer(ctx, bundleID, file, func(files *afc.Client) error {
			return files.Upload(file.path, bytes.NewReader(key))
		})
		if err == nil {
			return file, nil
		}
		if !errors.Is(err, housearrest.ErrRefused) {
			return containerFile{}, err
		}
		refused = E.Errors(refused, err)
	}
	return containerFile{}, &requestError{codeNoContainerAccess, refused}
}

func (s *Server) removeKey(taken *challenge) {
	ctx, cancel := context.WithTimeout(s.ctx, deviceTimeout)
	defer cancel()
	err := s.useContainer(ctx, taken.bundleID, taken.file, func(files *afc.Client) error {
		return files.Remove(taken.file.path)
	})
	if err != nil {
		s.logger.Warn(E.Cause(err, "remove ", taken.file.path, " of ", taken.bundleID))
	}
}

func (s *Server) useContainer(ctx context.Context, bundleID string, file containerFile, use func(files *afc.Client) error) error {
	select {
	case s.containers <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.containers }()
	return s.options.Connection.Use(ctx, func(ctx context.Context, device *coredevice.Device) error {
		conn, err := device.DialLockdownService(ctx, housearrest.Service)
		if err != nil {
			return err
		}
		defer context.AfterFunc(ctx, func() { conn.Close() })()
		defer conn.Close()
		err = file.vend(conn, bundleID)
		if err != nil {
			return err
		}
		return use(afc.New(conn))
	})
}
