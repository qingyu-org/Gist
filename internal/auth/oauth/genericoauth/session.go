package genericoauth

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/markbates/goth"
	"golang.org/x/oauth2"
)

// Session keeps the state of one authorization round trip.
type Session struct {
	AuthURL      string
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
	// CodeVerifier proves to the token endpoint that this client started the
	// authorization with the challenge sent by BeginAuth.
	CodeVerifier string
}

// GetAuthURL returns the url built by BeginAuth.
func (s Session) GetAuthURL() (string, error) {
	if s.AuthURL == "" {
		return "", errors.New(goth.NoAuthUrlErrorMessage)
	}
	return s.AuthURL, nil
}

// Authorize exchanges the callback code for an access token. The verifier
// stored by BeginAuth is sent along, so a provider that requires PKCE accepts
// the exchange.
func (s *Session) Authorize(provider goth.Provider, params goth.Params) (string, error) {
	p := provider.(*Provider)

	var opts []oauth2.AuthCodeOption
	if s.CodeVerifier != "" {
		opts = append(opts, oauth2.VerifierOption(s.CodeVerifier))
	}

	token, err := p.config.Exchange(goth.ContextForClient(p.Client()), params.Get("code"), opts...)
	if err != nil {
		return "", err
	}
	if !token.Valid() {
		return "", errors.New("invalid token received from provider")
	}

	s.AccessToken = token.AccessToken
	s.RefreshToken = token.RefreshToken
	s.ExpiresAt = token.Expiry

	return token.AccessToken, nil
}

// Marshal serialises the session for the state cookie.
func (s Session) Marshal() string {
	value, _ := json.Marshal(s)
	return string(value)
}

// String is the same as Marshal.
func (s Session) String() string {
	return s.Marshal()
}
