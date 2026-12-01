package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	oidcMaxResponseBytes = 1 << 20 // 1 MiB
	oidcClockSkew        = 60 * time.Second
)

var errOIDCSubjectMismatch = errors.New("auth: oidc subject mismatch")

// OIDCOptions configures an OpenID Connect relying party client.
type OIDCOptions struct {
	IssuerURL    string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	Scopes       []string
	AdminGroup   string
	GroupsClaim  string
}

// OIDCDiscovery holds the subset of OpenID Connect provider metadata used by Signal Book.
type OIDCDiscovery struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
	IntrospectionEndpoint string `json:"introspection_endpoint"`
}

// OIDCTokenResult holds verified identity claims and token metadata returned by Exchange.
type OIDCTokenResult struct {
	Subject           string
	Issuer            string
	Email             string
	PreferredUsername string
	RefreshToken      string
	ExpiresAt         time.Time
	Groups            []string
	GroupsResolved    bool
}

// OIDCClient performs OpenID Connect discovery, PKCE authorization URL generation,
// authorization code exchange, and ID token verification over an injected HTTP client.
type OIDCClient struct {
	opts       OIDCOptions
	httpClient *http.Client

	mu           sync.RWMutex
	discovery    OIDCDiscovery
	hasDiscovery bool
	jwks         []jwkKey
	hasJWKS      bool
}

// NewOIDCClient creates an OIDCClient using the shared injected httpClient.
func NewOIDCClient(opts OIDCOptions, httpClient *http.Client) *OIDCClient {
	return &OIDCClient{
		opts:       opts,
		httpClient: httpClient,
	}
}

// IsAdminGroupMember reports whether groups contains the configured OIDC admin group.
func (c *OIDCClient) IsAdminGroupMember(groups []string) bool {
	adminGroup := strings.TrimSpace(c.opts.AdminGroup)
	if adminGroup == "" {
		return false
	}
	return slices.Contains(groups, adminGroup)
}

// Discovery fetches and caches the provider's OpenID Connect discovery document.
func (c *OIDCClient) Discovery(ctx context.Context) (OIDCDiscovery, error) {
	c.mu.RLock()
	if c.hasDiscovery {
		disc := c.discovery
		c.mu.RUnlock()
		return disc, nil
	}
	c.mu.RUnlock()

	if c.httpClient == nil {
		return OIDCDiscovery{}, errors.New("auth: oidc http client is required")
	}
	issuer := strings.TrimRight(strings.TrimSpace(c.opts.IssuerURL), "/")
	if issuer == "" {
		return OIDCDiscovery{}, errors.New("auth: oidc issuer url is required")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/openid-configuration", nil)
	if err != nil {
		return OIDCDiscovery{}, fmt.Errorf("auth: build oidc discovery request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return OIDCDiscovery{}, fmt.Errorf("auth: fetch oidc discovery: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return OIDCDiscovery{}, fmt.Errorf("auth: oidc discovery returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, oidcMaxResponseBytes))
	if err != nil {
		return OIDCDiscovery{}, fmt.Errorf("auth: read oidc discovery: %w", err)
	}

	var disc OIDCDiscovery
	if err := json.Unmarshal(body, &disc); err != nil {
		return OIDCDiscovery{}, fmt.Errorf("auth: decode oidc discovery: %w", err)
	}
	if disc.Issuer == "" || disc.AuthorizationEndpoint == "" || disc.TokenEndpoint == "" || disc.JWKSURI == "" {
		return OIDCDiscovery{}, errors.New("auth: oidc discovery document is missing required endpoints")
	}

	c.mu.Lock()
	c.discovery = disc
	c.hasDiscovery = true
	c.mu.Unlock()

	return disc, nil
}

// BuildAuthURL generates a PKCE S256 authorization URL along with the state, nonce, and code verifier.
func (c *OIDCClient) BuildAuthURL(ctx context.Context) (authURL, state, nonce, codeVerifier string, err error) {
	disc, err := c.Discovery(ctx)
	if err != nil {
		return "", "", "", "", err
	}

	state, err = randomBase64URL(32)
	if err != nil {
		return "", "", "", "", fmt.Errorf("auth: generate oidc state: %w", err)
	}
	nonce, err = randomBase64URL(32)
	if err != nil {
		return "", "", "", "", fmt.Errorf("auth: generate oidc nonce: %w", err)
	}
	codeVerifier, err = randomBase64URL(32)
	if err != nil {
		return "", "", "", "", fmt.Errorf("auth: generate pkce verifier: %w", err)
	}

	challengeHash := sha256.Sum256([]byte(codeVerifier))
	codeChallenge := base64.RawURLEncoding.EncodeToString(challengeHash[:])

	scopes := c.opts.Scopes
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email"}
	}

	u, err := url.Parse(disc.AuthorizationEndpoint)
	if err != nil {
		return "", "", "", "", fmt.Errorf("auth: parse authorization endpoint: %w", err)
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", c.opts.ClientID)
	q.Set("redirect_uri", c.opts.RedirectURL)
	q.Set("scope", strings.Join(scopes, " "))
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()

	return u.String(), state, nonce, codeVerifier, nil
}

type oidcTokenResponse struct {
	IDToken      string `json:"id_token"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	TokenType    string `json:"token_type"`
}

// Exchange swaps an authorization code for tokens and verifies the returned ID token against provider JWKS.
func (c *OIDCClient) Exchange(ctx context.Context, code, codeVerifier, expectedNonce string) (OIDCTokenResult, error) {
	disc, err := c.Discovery(ctx)
	if err != nil {
		return OIDCTokenResult{}, err
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", c.opts.RedirectURL)
	form.Set("client_id", c.opts.ClientID)
	if c.opts.ClientSecret != "" {
		form.Set("client_secret", c.opts.ClientSecret)
	}
	if codeVerifier != "" {
		form.Set("code_verifier", codeVerifier)
	}

	tokResp, err := c.postTokenForm(ctx, disc, form)
	if err != nil {
		return OIDCTokenResult{}, err
	}
	if tokResp.IDToken == "" {
		return OIDCTokenResult{}, errors.New("auth: token response missing id_token")
	}

	claims, err := c.verifyIDToken(ctx, disc, tokResp.IDToken, expectedNonce)
	if err != nil {
		return OIDCTokenResult{}, err
	}

	now := time.Now().UTC()
	var expiresAt time.Time
	if tokResp.ExpiresIn > 0 {
		expiresAt = now.Add(time.Duration(tokResp.ExpiresIn) * time.Second)
	} else if claims.Exp > 0 {
		expiresAt = time.Unix(claims.Exp, 0).UTC()
	}

	result := OIDCTokenResult{
		Subject:           claims.Sub,
		Issuer:            claims.Iss,
		Email:             claims.Email,
		PreferredUsername: claims.PreferredUsername,
		RefreshToken:      tokResp.RefreshToken,
		ExpiresAt:         expiresAt,
	}

	adminGroupConfigured := strings.TrimSpace(c.opts.AdminGroup) != ""
	if tokResp.AccessToken != "" && (adminGroupConfigured || disc.UserinfoEndpoint != "") {
		groups, resolved, uiEmail, uiPreferredUsername, err := c.resolveGroupsFromBackend(ctx, disc, tokResp.AccessToken, claims.Sub)
		if err != nil {
			if errors.Is(err, errOIDCSubjectMismatch) || adminGroupConfigured {
				return OIDCTokenResult{}, err
			}
		} else {
			result.Groups = groups
			result.GroupsResolved = resolved
			if result.Email == "" && uiEmail != "" {
				result.Email = uiEmail
			}
			if result.PreferredUsername == "" && uiPreferredUsername != "" {
				result.PreferredUsername = uiPreferredUsername
			}
		}
	}

	return result, nil
}

// Refresh exchanges a stored OIDC refresh token at the provider's token endpoint
// and returns the refreshed token metadata and verified ID token claims (if returned).
func (c *OIDCClient) Refresh(ctx context.Context, refreshToken string) (OIDCTokenResult, error) {
	refreshToken = strings.TrimSpace(refreshToken)
	if refreshToken == "" {
		return OIDCTokenResult{}, errors.New("auth: refresh token is required")
	}

	disc, err := c.Discovery(ctx)
	if err != nil {
		return OIDCTokenResult{}, err
	}

	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", c.opts.ClientID)
	if c.opts.ClientSecret != "" {
		form.Set("client_secret", c.opts.ClientSecret)
	}

	tokResp, err := c.postTokenForm(ctx, disc, form)
	if err != nil {
		return OIDCTokenResult{}, err
	}

	var result OIDCTokenResult
	result.Issuer = disc.Issuer
	result.RefreshToken = tokResp.RefreshToken

	now := time.Now().UTC()
	if tokResp.ExpiresIn > 0 {
		result.ExpiresAt = now.Add(time.Duration(tokResp.ExpiresIn) * time.Second)
	}

	if tokResp.IDToken != "" {
		claims, err := c.verifyIDToken(ctx, disc, tokResp.IDToken, "")
		if err != nil {
			return OIDCTokenResult{}, err
		}
		result.Subject = claims.Sub
		result.Issuer = claims.Iss
		result.Email = claims.Email
		result.PreferredUsername = claims.PreferredUsername
		if result.ExpiresAt.IsZero() && claims.Exp > 0 {
			result.ExpiresAt = time.Unix(claims.Exp, 0).UTC()
		}
	}

	adminGroupConfigured := strings.TrimSpace(c.opts.AdminGroup) != ""
	if tokResp.AccessToken != "" && (adminGroupConfigured || disc.UserinfoEndpoint != "") {
		groups, resolved, uiEmail, uiPreferredUsername, err := c.resolveGroupsFromBackend(ctx, disc, tokResp.AccessToken, result.Subject)
		if err != nil {
			if errors.Is(err, errOIDCSubjectMismatch) {
				return OIDCTokenResult{}, err
			}
			result.GroupsResolved = false
		} else {
			result.Groups = groups
			result.GroupsResolved = resolved
			if result.Email == "" && uiEmail != "" {
				result.Email = uiEmail
			}
			if result.PreferredUsername == "" && uiPreferredUsername != "" {
				result.PreferredUsername = uiPreferredUsername
			}
		}
	}

	return result, nil
}

// resolveGroupsFromBackend queries the OIDC provider's UserInfo endpoint (and falls
// back to the token introspection endpoint when available) using the injected HTTP
// client so group membership is verified directly against the backend provider.
func (c *OIDCClient) resolveGroupsFromBackend(
	ctx context.Context,
	disc OIDCDiscovery,
	accessToken, expectedSub string,
) (groups []string, resolved bool, email string, preferredUsername string, err error) {
	if c.httpClient == nil {
		return nil, false, "", "", errors.New("auth: oidc http client is required")
	}

	groupsClaim := strings.TrimSpace(c.opts.GroupsClaim)
	if groupsClaim == "" {
		groupsClaim = "groups"
	}

	var backendErr error

	if disc.UserinfoEndpoint != "" && accessToken != "" {
		payload, uiErr := c.fetchUserInfo(ctx, disc.UserinfoEndpoint, accessToken)
		if uiErr != nil {
			backendErr = uiErr
		} else {
			if err := verifyClaimSubject(payload, expectedSub); err != nil {
				return nil, false, "", "", err
			}
			if v, ok := payload["email"].(string); ok {
				email = strings.TrimSpace(v)
			}
			if v, ok := payload["preferred_username"].(string); ok {
				preferredUsername = strings.TrimSpace(v)
			}
			if rawGroups, exists := payload[groupsClaim]; exists {
				groups = parseOIDCGroupsClaim(rawGroups)
				resolved = true
			}
		}
	}

	if !resolved && disc.IntrospectionEndpoint != "" && accessToken != "" && c.opts.ClientSecret != "" {
		payload, introErr := c.introspectAccessToken(ctx, disc.IntrospectionEndpoint, accessToken)
		if introErr != nil {
			if backendErr == nil {
				backendErr = introErr
			}
		} else {
			active, _ := payload["active"].(bool)
			if !active {
				if backendErr == nil {
					backendErr = errors.New("auth: oidc token introspection reported inactive token")
				}
			} else {
				if err := verifyClaimSubject(payload, expectedSub); err != nil {
					return nil, false, "", "", err
				}
				if email == "" {
					if v, ok := payload["email"].(string); ok {
						email = strings.TrimSpace(v)
					}
				}
				if preferredUsername == "" {
					if v, ok := payload["preferred_username"].(string); ok {
						preferredUsername = strings.TrimSpace(v)
					}
				}
				if rawGroups, exists := payload[groupsClaim]; exists {
					groups = parseOIDCGroupsClaim(rawGroups)
					resolved = true
				}
				backendErr = nil
			}
		}
	}

	return groups, resolved, email, preferredUsername, backendErr
}

func (c *OIDCClient) fetchUserInfo(ctx context.Context, endpoint, accessToken string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("auth: build userinfo request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("auth: userinfo request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, oidcMaxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("auth: read userinfo response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth: userinfo endpoint returned status %d", resp.StatusCode)
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("auth: decode userinfo response: %w", err)
	}
	return payload, nil
}

func (c *OIDCClient) introspectAccessToken(ctx context.Context, endpoint, accessToken string) (map[string]any, error) {
	form := url.Values{}
	form.Set("token", accessToken)
	form.Set("token_type_hint", "access_token")
	form.Set("client_id", c.opts.ClientID)
	form.Set("client_secret", c.opts.ClientSecret)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("auth: build introspection request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("auth: introspection request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, oidcMaxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("auth: read introspection response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth: introspection endpoint returned status %d", resp.StatusCode)
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("auth: decode introspection response: %w", err)
	}
	return payload, nil
}

func verifyClaimSubject(payload map[string]any, expectedSub string) error {
	if expectedSub == "" {
		return nil
	}
	rawSub, exists := payload["sub"]
	if !exists {
		return nil
	}
	sub, ok := rawSub.(string)
	if !ok {
		return fmt.Errorf("%w: non-string sub claim", errOIDCSubjectMismatch)
	}
	if sub != expectedSub {
		return fmt.Errorf("%w: got %q, want %q", errOIDCSubjectMismatch, sub, expectedSub)
	}
	return nil
}

func parseOIDCGroupsClaim(raw any) []string {
	switch v := raw.(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					out = append(out, trimmed)
				}
			}
		}
		return out
	case string:
		var parts []string
		if strings.Contains(v, ",") {
			parts = strings.Split(v, ",")
		} else {
			parts = strings.Fields(v)
		}
		out := make([]string, 0, len(parts))
		for _, part := range parts {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	default:
		return nil
	}
}

func (c *OIDCClient) postTokenForm(ctx context.Context, disc OIDCDiscovery, form url.Values) (oidcTokenResponse, error) {
	if c.httpClient == nil {
		return oidcTokenResponse{}, errors.New("auth: oidc http client is required")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, disc.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return oidcTokenResponse{}, fmt.Errorf("auth: build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return oidcTokenResponse{}, fmt.Errorf("auth: token request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, oidcMaxResponseBytes))
	if err != nil {
		return oidcTokenResponse{}, fmt.Errorf("auth: read token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return oidcTokenResponse{}, fmt.Errorf("auth: token endpoint returned status %d", resp.StatusCode)
	}

	var tokResp oidcTokenResponse
	if err := json.Unmarshal(body, &tokResp); err != nil {
		return oidcTokenResponse{}, fmt.Errorf("auth: decode token response: %w", err)
	}
	return tokResp, nil
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

type idTokenClaims struct {
	Iss               string      `json:"iss"`
	Sub               string      `json:"sub"`
	Aud               jwtAudience `json:"aud"`
	Azp               string      `json:"azp"`
	Exp               int64       `json:"exp"`
	Nbf               int64       `json:"nbf"`
	Nonce             string      `json:"nonce"`
	Email             string      `json:"email"`
	PreferredUsername string      `json:"preferred_username"`
}

type jwtAudience []string

func (a *jwtAudience) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		*a = jwtAudience{single}
		return nil
	}
	var multi []string
	if err := json.Unmarshal(data, &multi); err != nil {
		return fmt.Errorf("auth: decode jwt aud claim: %w", err)
	}
	*a = jwtAudience(multi)
	return nil
}

type jwksDocument struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (c *OIDCClient) verifyIDToken(ctx context.Context, disc OIDCDiscovery, rawToken, expectedNonce string) (idTokenClaims, error) {
	parts := strings.Split(rawToken, ".")
	if len(parts) != 3 {
		return idTokenClaims{}, errors.New("auth: malformed id_token")
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return idTokenClaims{}, fmt.Errorf("auth: decode id_token header: %w", err)
	}
	var hdr jwtHeader
	if err := json.Unmarshal(headerBytes, &hdr); err != nil {
		return idTokenClaims{}, fmt.Errorf("auth: parse id_token header: %w", err)
	}
	if hdr.Alg != "RS256" && hdr.Alg != "ES256" {
		return idTokenClaims{}, fmt.Errorf("auth: unsupported id_token alg %q", hdr.Alg)
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return idTokenClaims{}, fmt.Errorf("auth: decode id_token payload: %w", err)
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return idTokenClaims{}, fmt.Errorf("auth: decode id_token signature: %w", err)
	}

	key, err := c.findJWK(ctx, disc.JWKSURI, hdr.Kid, hdr.Alg)
	if err != nil {
		return idTokenClaims{}, err
	}

	signingInput := []byte(parts[0] + "." + parts[1])
	if err := verifyJWTSignature(hdr.Alg, key, signingInput, sigBytes); err != nil {
		return idTokenClaims{}, err
	}

	var claims idTokenClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return idTokenClaims{}, fmt.Errorf("auth: parse id_token claims: %w", err)
	}

	if claims.Iss != disc.Issuer {
		return idTokenClaims{}, fmt.Errorf("auth: id_token issuer mismatch: got %q, want %q", claims.Iss, disc.Issuer)
	}
	if claims.Sub == "" {
		return idTokenClaims{}, errors.New("auth: id_token missing sub claim")
	}
	if !slices.Contains(claims.Aud, c.opts.ClientID) {
		return idTokenClaims{}, errors.New("auth: id_token audience does not contain client_id")
	}
	if len(claims.Aud) > 1 && claims.Azp != "" && claims.Azp != c.opts.ClientID {
		return idTokenClaims{}, errors.New("auth: id_token azp does not match client_id")
	}

	now := time.Now().UTC()
	if claims.Exp == 0 || now.After(time.Unix(claims.Exp, 0).UTC().Add(oidcClockSkew)) {
		return idTokenClaims{}, errors.New("auth: id_token has expired")
	}
	if claims.Nbf != 0 && now.Add(oidcClockSkew).Before(time.Unix(claims.Nbf, 0).UTC()) {
		return idTokenClaims{}, errors.New("auth: id_token is not yet valid")
	}
	if expectedNonce != "" && subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(expectedNonce)) != 1 {
		return idTokenClaims{}, errors.New("auth: id_token nonce mismatch")
	}

	return claims, nil
}

func (c *OIDCClient) findJWK(ctx context.Context, jwksURI, kid, alg string) (jwkKey, error) {
	keys, err := c.getJWKS(ctx, jwksURI, false)
	if err != nil {
		return jwkKey{}, err
	}
	if k, ok := matchJWK(keys, kid, alg); ok {
		return k, nil
	}

	// Refresh once on cache miss to handle provider key rotation.
	keys, err = c.getJWKS(ctx, jwksURI, true)
	if err != nil {
		return jwkKey{}, err
	}
	if k, ok := matchJWK(keys, kid, alg); ok {
		return k, nil
	}
	return jwkKey{}, fmt.Errorf("auth: no matching jwk found for kid %q and alg %q", kid, alg)
}

func (c *OIDCClient) getJWKS(ctx context.Context, jwksURI string, forceRefresh bool) ([]jwkKey, error) {
	if !forceRefresh {
		c.mu.RLock()
		if c.hasJWKS {
			keys := slices.Clone(c.jwks)
			c.mu.RUnlock()
			return keys, nil
		}
		c.mu.RUnlock()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return nil, fmt.Errorf("auth: build jwks request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("auth: fetch jwks: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth: jwks endpoint returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, oidcMaxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("auth: read jwks: %w", err)
	}

	var doc jwksDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("auth: decode jwks: %w", err)
	}

	c.mu.Lock()
	c.jwks = doc.Keys
	c.hasJWKS = true
	c.mu.Unlock()

	return slices.Clone(doc.Keys), nil
}

func matchJWK(keys []jwkKey, kid, alg string) (jwkKey, bool) {
	wantKty := "RSA"
	if alg == "ES256" {
		wantKty = "EC"
	}

	var fallback jwkKey
	fallbackCount := 0

	for _, k := range keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if k.Kty != wantKty {
			continue
		}
		if k.Alg != "" && k.Alg != alg {
			continue
		}
		if kid != "" {
			if k.Kid == kid {
				return k, true
			}
			continue
		}
		fallback = k
		fallbackCount++
	}

	if kid == "" && fallbackCount == 1 {
		return fallback, true
	}
	return jwkKey{}, false
}

func verifyJWTSignature(alg string, key jwkKey, signingInput, sig []byte) error {
	digest := sha256.Sum256(signingInput)

	switch alg {
	case "RS256":
		pub, err := parseRSAPublicKey(key)
		if err != nil {
			return err
		}
		if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sig); err != nil {
			return fmt.Errorf("auth: invalid rs256 signature: %w", err)
		}
		return nil
	case "ES256":
		pub, err := parseECDSAP256PublicKey(key)
		if err != nil {
			return err
		}
		if len(sig) != 64 {
			return errors.New("auth: invalid es256 signature length")
		}
		r := new(big.Int).SetBytes(sig[:32])
		s := new(big.Int).SetBytes(sig[32:])
		if !ecdsa.Verify(pub, digest[:], r, s) {
			return errors.New("auth: invalid es256 signature")
		}
		return nil
	default:
		return fmt.Errorf("auth: unsupported id_token alg %q", alg)
	}
}

func parseRSAPublicKey(key jwkKey) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(key.N)
	if err != nil || len(nBytes) == 0 {
		return nil, errors.New("auth: invalid rsa jwk modulus")
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(key.E)
	if err != nil || len(eBytes) == 0 || len(eBytes) > 8 {
		return nil, errors.New("auth: invalid rsa jwk exponent")
	}

	var eVal uint64
	for _, b := range eBytes {
		eVal = (eVal << 8) | uint64(b)
	}
	if eVal < 3 || eVal > uint64(int(^uint(0)>>1)) {
		return nil, errors.New("auth: rsa jwk exponent out of range")
	}

	return &rsa.PublicKey{
		N: new(big.Int).SetBytes(nBytes),
		E: int(eVal),
	}, nil
}

func parseECDSAP256PublicKey(key jwkKey) (*ecdsa.PublicKey, error) {
	if key.Crv != "P-256" {
		return nil, fmt.Errorf("auth: unsupported ec curve %q", key.Crv)
	}
	xBytes, err := base64.RawURLEncoding.DecodeString(key.X)
	if err != nil || len(xBytes) == 0 || len(xBytes) > 32 {
		return nil, errors.New("auth: invalid ec jwk x coordinate")
	}
	yBytes, err := base64.RawURLEncoding.DecodeString(key.Y)
	if err != nil || len(yBytes) == 0 || len(yBytes) > 32 {
		return nil, errors.New("auth: invalid ec jwk y coordinate")
	}

	var uncompressed [65]byte
	uncompressed[0] = 0x04
	copy(uncompressed[1+32-len(xBytes):33], xBytes)
	copy(uncompressed[33+32-len(yBytes):65], yBytes)

	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), uncompressed[:])
	if err != nil {
		return nil, fmt.Errorf("auth: invalid p-256 public key: %w", err)
	}
	return pub, nil
}

func randomBase64URL(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
