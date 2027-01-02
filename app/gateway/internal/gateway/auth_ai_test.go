package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"strata/pkg/authx"
)

type fakeSessionChecker struct {
	exists bool
}

func (f fakeSessionChecker) Exists(context.Context, int64, int) (bool, error) {
	return f.exists, nil
}

func gatewayAuthTestServer(t *testing.T, sessions SessionChecker) (*Server, http.Handler) {
	t.Helper()
	auth, err := authx.NewAuthenticator("gateway-test-secret", "strata")
	if err != nil {
		t.Fatalf("NewAuthenticator failed: %v", err)
	}
	s := &Server{auth: auth, sessions: sessions}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return s, s.authMiddleware(next)
}

func signGatewayTestToken(t *testing.T, tokenType string) string {
	t.Helper()
	auth, err := authx.NewAuthenticator("gateway-test-secret", "strata")
	if err != nil {
		t.Fatalf("NewAuthenticator failed: %v", err)
	}
	token, err := auth.Sign(authx.Claims{
		UserID:       12,
		Username:     "admin",
		CompanyID:    1,
		Roles:        []string{"super_admin"},
		TokenType:    tokenType,
		TokenVersion: 1,
	})
	if err != nil {
		t.Fatalf("Sign failed: %v", err)
	}
	return token
}

func TestAuthMiddlewareMCPRequiresPAT(t *testing.T) {
	_, handler := gatewayAuthTestServer(t, fakeSessionChecker{exists: false})
	pat := "plat_pat_0123abcd_" + strings.Repeat("A", 43)

	cases := []struct {
		name       string
		method     string
		path       string
		token      string
		wantStatus int
		wantBody   string
	}{
		{"pat on mcp passes through", http.MethodPost, "/api/v1/ai/mcp", pat, http.StatusOK, ""},
		{"missing token on mcp rejected", http.MethodPost, "/api/v1/ai/mcp", "", http.StatusUnauthorized, "MCP_REQUIRES_PAT"},
		{"jwt on mcp rejected", http.MethodPost, "/api/v1/ai/mcp", signGatewayTestToken(t, authx.TokenTypeAccess), http.StatusUnauthorized, "MCP_REQUIRES_PAT"},
		{"pat on other ai path rejected", http.MethodGet, "/api/v1/ai/pats", pat, http.StatusUnauthorized, "MCP_REQUIRES_PAT"},
		{"pat on iam path rejected", http.MethodGet, "/api/v1/iam/me", pat, http.StatusUnauthorized, "MCP_REQUIRES_PAT"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.wantStatus {
			t.Errorf("%s: status = %d, want %d body=%s", tc.name, rec.Code, tc.wantStatus, rec.Body.String())
		}
		if tc.wantBody != "" && !strings.Contains(rec.Body.String(), tc.wantBody) {
			t.Errorf("%s: body = %s, want contains %q", tc.name, rec.Body.String(), tc.wantBody)
		}
	}
}

func TestAuthMiddlewareSessionSkippedForAIActor(t *testing.T) {
	_, handler := gatewayAuthTestServer(t, fakeSessionChecker{exists: false})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/ai/pats", nil)
	req.Header.Set("Authorization", "Bearer "+signGatewayTestToken(t, "ai_actor"))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ai_actor token should skip session check, got %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/ai/pats", nil)
	req.Header.Set("Authorization", "Bearer "+signGatewayTestToken(t, authx.TokenTypeAccess))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("normal token with invalid session should be 401, got %d", rec.Code)
	}

	_, handlerWithSession := gatewayAuthTestServer(t, fakeSessionChecker{exists: true})
	req = httptest.NewRequest(http.MethodGet, "/api/v1/ai/pats", nil)
	req.Header.Set("Authorization", "Bearer "+signGatewayTestToken(t, authx.TokenTypeAccess))
	rec = httptest.NewRecorder()
	handlerWithSession.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("normal token with valid session should pass, got %d", rec.Code)
	}
}

func TestAIPathMetadataAndInternalSkip(t *testing.T) {
	if shouldCaptureAPILog("/internal/workflow/ai-tasks/1/context") {
		t.Fatal("/internal/ paths must not be captured into sys_api_log")
	}
	if !shouldCaptureAPILog("/api/v1/ai/mcp") {
		t.Fatal("MCP path should still be captured")
	}
	cases := []struct {
		method, path, fn string
	}{
		{"POST", "/api/v1/ai/mcp", "Call MCP tool"},
		{"POST", "/api/v1/ai/pats", "Create personal access token"},
		{"GET", "/api/v1/ai/pats", "List personal access tokens"},
		{"DELETE", "/api/v1/ai/pats/123", "Revoke personal access token"},
		{"GET", "/api/v1/ai/actions", "List AI pending actions"},
		{"GET", "/api/v1/ai/actions/9", "Get AI pending action detail"},
		{"POST", "/api/v1/ai/actions/9/confirm", "Confirm AI pending action"},
		{"POST", "/api/v1/ai/actions/9/reject", "Reject AI pending action"},
		{"GET", "/api/v1/ai/tools", "List AI tools"},
		{"PUT", "/api/v1/ai/tools/strata_me", "Update AI tool"},
		{"POST", "/api/v1/workflow/ai-tasks/77/retry", "Retry AI task"},
	}
	for _, tc := range cases {
		_, fn, module := ResolveAPI(tc.method, tc.path)
		if fn != tc.fn {
			t.Errorf("ResolveAPI(%s,%s) fn = %q, want %q", tc.method, tc.path, fn, tc.fn)
		}
		if module != "ai" && module != "workflow" {
			t.Errorf("ResolveAPI(%s,%s) module = %q", tc.method, tc.path, module)
		}
	}
}

func TestGatewayRoutesIncludeAI(t *testing.T) {
	if got := defaultServicePorts["ai"]; got != 8091 {
		t.Fatalf("ai port = %d", got)
	}
	found := false
	for _, name := range serviceNames() {
		if name == "ai" {
			found = true
		}
	}
	if !found {
		t.Fatal("serviceNames should contain ai")
	}
	routes, err := buildRoutes(func(key string) (string, bool) { return "", false })
	if err != nil {
		t.Fatalf("buildRoutes failed: %v", err)
	}
	hasAI := false
	for _, r := range routes {
		if r.prefix == "/api/v1/ai" && r.service == "ai" && strings.Contains(r.target.String(), "8091") {
			hasAI = true
		}
	}
	if !hasAI {
		t.Fatalf("routes missing /api/v1/ai -> :8091: %+v", routes)
	}
}
