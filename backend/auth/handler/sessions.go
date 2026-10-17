package handler

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
)

type SessionHandler struct {
	DB     *sql.DB
	Config *config.Config
}

func (h *SessionHandler) Verify(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var request struct {
		Token string `json:"token"`
	}
	if !httpx.DecodeJSON(w, r, &request) {
		return
	}
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || auth.VerifyCredentialProof(request.Token, parts[1], h.Config.JWTSecret, auth.SessionResolverAudience) != nil {
		httpx.WriteError(w, 401, "invalid service authorization")
		return
	}
	claims, err := auth.ParseToken(request.Token, h.Config.JWTSecret, h.Config.JWTIssuer, h.Config.JWTAudience)
	if err != nil || claims.APITokenID != "" {
		httpx.WriteError(w, 401, "invalid session")
		return
	}
	var active bool
	err = h.DB.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND role=$2 AND email=$3 AND session_version=$4 AND ($5='' OR EXISTS(SELECT 1 FROM browser_sessions s WHERE s.id=NULLIF($5,'')::uuid AND s.user_id=users.id AND s.session_version=users.session_version AND s.expires_at>now())))", claims.UserID, claims.Role, claims.Email, claims.SessionVersion, claims.ID).Scan(&active)
	if err != nil {
		httpx.WriteError(w, 503, "credential verification unavailable")
		return
	}
	if !active {
		httpx.WriteError(w, 401, "invalid session")
		return
	}
	proof, err := auth.CredentialProof(parts[1], h.Config.JWTSecret, auth.SessionResultAudience)
	if err != nil {
		httpx.WriteError(w, 503, "credential verification unavailable")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"proof": proof})
}
