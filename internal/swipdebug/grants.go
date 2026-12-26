package swipdebug

import (
	E "github.com/sagernet/sing/common/exceptions"
)

type Grant struct {
	BundleID string
	Allowed  bool
}

func (s *Server) saveGrant(app App, allowed bool) error {
	s.access.Lock()
	defer s.access.Unlock()
	err := s.options.SaveGrant(app, Grant{BundleID: app.BundleID, Allowed: allowed})
	if err != nil {
		return E.Cause(err, "save the answer to ", app.BundleID)
	}
	s.grants[app.BundleID] = allowed
	return nil
}

func (s *Server) answer(bundleID string) (allowed, answered bool) {
	s.access.Lock()
	defer s.access.Unlock()
	allowed, answered = s.grants[bundleID]
	return
}

func (s *Server) SetAllowed(bundleID string, allowed bool) {
	s.access.Lock()
	defer s.access.Unlock()
	s.grants[bundleID] = allowed
	if !allowed {
		s.cancelSessionsLocked(bundleID)
	}
}

func (s *Server) DeleteGrant(bundleID string) {
	s.access.Lock()
	defer s.access.Unlock()
	delete(s.grants, bundleID)
	s.cancelSessionsLocked(bundleID)
}

func (s *Server) cancelSessionsLocked(bundleID string) {
	delete(s.sessionKeys, bundleID)
	for peer := range s.sessions {
		if peer.granted && peer.bundleID == bundleID {
			peer.cancel()
		}
	}
}
