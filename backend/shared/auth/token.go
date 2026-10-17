package auth

import (
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
)

const (
	RoleViewer = string(api.Viewer)
	RoleEditor = string(api.Editor)
	RoleAdmin  = string(api.Admin)
)

type Claims struct {
	SessionVersion int64    `json:"session_version,omitempty"`
	APITokenID     string   `json:"api_token_id,omitempty"`
	Scopes         []string `json:"scopes,omitempty"`
	UserID         string   `json:"user_id"`
	Email          string   `json:"email"`
	Role           string   `json:"role"`
	jwt.RegisteredClaims
}

func ValidRole(role string) bool {
	return role == RoleViewer || role == RoleEditor || role == RoleAdmin
}

func ValidateSecret(secret string) error {
	if len(strings.TrimSpace(secret)) < 32 {
		return fmt.Errorf("JWT_SECRET must contain at least 32 bytes; generate a random secret")
	}
	return nil
}

func IssueToken(secret, issuer, audience, userID, email, role string, expiry time.Duration, sessionVersion int64) (string, error) {
	return issueToken(secret, issuer, audience, userID, email, role, expiry, sessionVersion, "")
}
func IssueBrowserToken(secret, issuer, audience, userID, email, role string, expiry time.Duration, sessionVersion int64, sessionID string) (string, error) {
	id, err := uuid.Parse(sessionID)
	if err != nil || id == uuid.Nil {
		return "", fmt.Errorf("invalid browser session ID")
	}
	return issueToken(secret, issuer, audience, userID, email, role, expiry, sessionVersion, sessionID)
}
func issueToken(secret, issuer, audience, userID, email, role string, expiry time.Duration, sessionVersion int64, sessionID string) (string, error) {
	if err := ValidateSecret(secret); err != nil {
		return "", err
	}
	if issuer == "" || audience == "" || expiry <= 0 {
		return "", fmt.Errorf("invalid token configuration")
	}
	id, err := uuid.Parse(userID)
	if err != nil || id == uuid.Nil || !ValidRole(role) || email == "" || sessionVersion < 1 {
		return "", fmt.Errorf("invalid user claims")
	}
	now := time.Now()
	claims := Claims{
		UserID: userID, Email: email, Role: role, SessionVersion: sessionVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			ID: sessionID, Issuer: issuer, Subject: userID, Audience: jwt.ClaimStrings{audience},
			ExpiresAt: jwt.NewNumericDate(now.Add(expiry)), IssuedAt: jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

func ParseToken(raw, secret, issuer, audience string) (*Claims, error) {
	if err := ValidateSecret(secret); err != nil {
		return nil, err
	}
	if issuer == "" || audience == "" {
		return nil, fmt.Errorf("invalid token configuration")
	}
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(token *jwt.Token) (interface{}, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(),
		jwt.WithIssuer(issuer), jwt.WithAudience(audience), jwt.WithIssuedAt())
	if err != nil || !token.Valid {
		return nil, fmt.Errorf("invalid or expired token")
	}
	id, err := uuid.Parse(claims.UserID)
	if err != nil || id == uuid.Nil || claims.Subject != claims.UserID ||
		!ValidRole(claims.Role) || claims.Email == "" || claims.IssuedAt == nil ||
		claims.ExpiresAt == nil || !claims.ExpiresAt.After(claims.IssuedAt.Time) ||
		(claims.APITokenID == "" && claims.SessionVersion < 1) {
		return nil, fmt.Errorf("invalid token claims")
	}
	if claims.ID != "" {
		id, err := uuid.Parse(claims.ID)
		if err != nil || id == uuid.Nil {
			return nil, fmt.Errorf("invalid session ID")
		}
	}
	return claims, nil
}
