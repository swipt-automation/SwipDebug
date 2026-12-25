package swipdebug

import (
	"crypto/rand"
	"slices"
	"strings"

	"github.com/google/uuid"
)

type Grant struct {
	BundleID string
	Identity string
	Key      []byte
}

func (s *Server) grant(peer *session, app App) (*grantResult, error) {
	added := Grant{BundleID: app.BundleID, Identity: strings.ToUpper(uuid.NewString()), Key: make([]byte, keyLength)}
	rand.Read(added.Key)
	s.access.Lock()
	defer s.access.Unlock()
	err := s.options.SaveGrant(app, added)
	if err != nil {
		return nil, err
	}
	s.removeGrantLocked(app.BundleID)
	s.grants = append(s.grants, added)
	peer.granted = true
	return &grantResult{Identity: added.Identity, Key: added.Key}, nil
}

func (s *Server) removeGrantLocked(bundleID string) {
	s.grants = slices.DeleteFunc(s.grants, func(it Grant) bool { return it.BundleID == bundleID })
}

func (s *Server) Revoke(bundleID string) {
	s.access.Lock()
	defer s.access.Unlock()
	s.removeGrantLocked(bundleID)
	for peer := range s.sessions {
		if peer.granted && peer.bundleID == bundleID {
			peer.cancel()
		}
	}
}
