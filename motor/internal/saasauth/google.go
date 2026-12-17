// Package saasauth implements account login for the isolated SaaS registry.
// It does not authenticate requests to the legacy single-owner Motor.
package saasauth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type Identity struct {
	Subject, Email, Name string
}

type Provider interface {
	AuthorizationURL(state, nonce, verifier string) string
	Verify(ctx context.Context, code, verifier, nonce string) (Identity, error)
}

type Google struct {
	config   oauth2.Config
	verifier *oidc.IDTokenVerifier
	client   *http.Client
}

// NewGoogle discovers the official Google OIDC endpoints at startup. The
// caller provides an exact redirect URL from its own configured HTTPS origin.
func NewGoogle(ctx context.Context, clientID, clientSecret, redirectURL string) (*Google, error) {
	if clientID == "" || clientSecret == "" || redirectURL == "" {
		return nil, errors.New("configuración Google incompleta")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	ctx = oidc.ClientContext(ctx, client)
	provider, err := oidc.NewProvider(ctx, "https://accounts.google.com")
	if err != nil {
		return nil, err
	}
	return &Google{
		config: oauth2.Config{
			ClientID: clientID, ClientSecret: clientSecret, RedirectURL: redirectURL,
			Endpoint: provider.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "email", "profile"},
		},
		verifier: provider.Verifier(&oidc.Config{ClientID: clientID}),
		client:   client,
	}, nil
}

func (g *Google) AuthorizationURL(state, nonce, verifier string) string {
	return g.config.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier))
}

func (g *Google) Verify(ctx context.Context, code, pkceVerifier, nonce string) (Identity, error) {
	if g.client != nil {
		ctx = oidc.ClientContext(ctx, g.client)
	}
	token, err := g.config.Exchange(ctx, code, oauth2.VerifierOption(pkceVerifier))
	if err != nil {
		return Identity{}, errors.New("no se pudo completar el acceso Google")
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		return Identity{}, errors.New("Google no devolvió un ID token")
	}
	verified, err := g.verifier.Verify(ctx, raw)
	if err != nil {
		return Identity{}, errors.New("identidad Google no verificable")
	}
	if subtle.ConstantTimeCompare([]byte(verified.Nonce), []byte(nonce)) != 1 || nonce == "" {
		return Identity{}, errors.New("nonce de Google inválido")
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		Authorized    string `json:"azp"`
	}
	if err := verified.Claims(&claims); err != nil || !claims.EmailVerified || claims.Email == "" || verified.Subject == "" ||
		(claims.Authorized != "" && claims.Authorized != g.config.ClientID) ||
		(len(verified.Audience) > 1 && claims.Authorized != g.config.ClientID) {
		return Identity{}, errors.New("identidad Google incompleta o no autorizada")
	}
	return Identity{Subject: verified.Subject, Email: claims.Email, Name: claims.Name}, nil
}
