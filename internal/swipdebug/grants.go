package swipdebug

import (
	"crypto/rand"
	"slices"
	"strings"

	E "github.com/sagernet/sing/common/exceptions"

	"github.com/google/uuid"
)

// Grant is the person's answer to an app. It has no Identity and no Key until
// the app gets access.
type Grant struct {
	BundleID string
	Allowed  bool
	Identity string
	Key      []byte
}

func (s *Server) grant(app App) (*grantResult, error) {
	added := Grant{BundleID: app.BundleID, Allowed: true, Identity: strings.ToUpper(uuid.NewString()), Key: make([]byte, keyLength)}
	rand.Read(added.Key)
	err := s.saveGrant(app, added)
	if err != nil {
		return nil, err
	}
	return &grantResult{Identity: added.Identity, Key: added.Key}, nil
}

func (s *Server) saveGrant(app App, grant Grant) error {
	s.access.Lock()
	defer s.access.Unlock()
	err := s.options.SaveGrant(app, grant)
	if err != nil {
		return E.Cause(err, "save the answer to ", app.BundleID)
	}
	s.grants = slices.DeleteFunc(s.grants, func(it Grant) bool { return it.BundleID == app.BundleID })
	s.grants = append(s.grants, grant)
	return nil
}

func (s *Server) answer(bundleID string) (allowed, answered bool) {
	s.access.Lock()
	defer s.access.Unlock()
	index := slices.IndexFunc(s.grants, func(it Grant) bool { return it.BundleID == bundleID })
	if index < 0 {
		return false, false
	}
	return s.grants[index].Allowed, true
}

func (s *Server) SetAllowed(bundleID string, allowed bool) {
	s.access.Lock()
	defer s.access.Unlock()
	for index := range s.grants {
		if s.grants[index].BundleID == bundleID {
			s.grants[index].Allowed = allowed
		}
	}
	if !allowed {
		s.cancelSessionsLocked(bundleID)
	}
}

func (s *Server) DeleteGrant(bundleID string) {
	s.access.Lock()
	defer s.access.Unlock()
	s.grants = slices.DeleteFunc(s.grants, func(it Grant) bool { return it.BundleID == bundleID })
	s.cancelSessionsLocked(bundleID)
}

func (s *Server) cancelSessionsLocked(bundleID string) {
	for peer := range s.sessions {
		if peer.granted && peer.bundleID == bundleID {
			peer.cancel()
		}
	}
}
