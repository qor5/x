package login

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMiddlewarePublicPaths(t *testing.T) {
	b := New().Secret("test-secret").PublicPathPrefixes("/static/", "/favicon.ico")
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := b.Middleware()(next)

	for _, c := range []struct {
		name   string
		path   string
		expect int
	}{
		{name: "static extension outside public paths", path: "/orders/1.js", expect: http.StatusFound},
		{name: "uppercase static extension outside public paths", path: "/orders/1.CSS", expect: http.StatusFound},
		{name: "no extension", path: "/orders/1", expect: http.StatusFound},
		{name: "login assets", path: "/auth/assets/style.css", expect: http.StatusOK},
		{name: "declared prefix", path: "/static/logo.png", expect: http.StatusOK},
		{name: "declared exact path", path: "/favicon.ico", expect: http.StatusOK},
		{name: "declared prefix but not static", path: "/static/orders", expect: http.StatusFound},
		{name: "unclean path", path: "/static/../orders/1.js", expect: http.StatusFound},
		{name: "prefix without trailing slash boundary", path: "/staticx/a.js", expect: http.StatusFound},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, c.path, nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != c.expect {
				t.Errorf("GET %s: expect %d, got %d", c.path, c.expect, w.Code)
			}
		})
	}
}

func TestMiddlewareUnmountedRoutesRequireLogin(t *testing.T) {
	type user struct {
		ID uint
		UserPass
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	// set directly: OAuthProviders would register providers in goth's global state
	withOAuth := func(b *Builder) *Builder {
		b.oauthEnabled = true
		return b
	}
	const anonymous, passedThrough = http.StatusFound, http.StatusOK

	for _, c := range []struct {
		name   string
		b      *Builder
		expect map[string]int
	}{
		{
			name: "everything enabled",
			b:    withOAuth(New().Secret("test-secret").UserModel(&user{})),
			expect: map[string]int{
				"/auth/userpass/login":           passedThrough,
				"/auth/do-reset-password":        passedThrough,
				"/auth/reset-password":           passedThrough,
				"/auth/forget-password":          passedThrough,
				"/auth/send-reset-password-link": passedThrough,
				"/auth/reset-password-link-sent": passedThrough,
				"/auth/2fa/totp/do":              passedThrough,
				"/auth/begin":                    passedThrough,
				"/auth/callback":                 passedThrough,
				"/auth/callback-complete":        passedThrough,
			},
		},
		{
			name: "forget password and TOTP disabled",
			b:    New().Secret("test-secret").UserModel(&user{}).NoForgetPasswordLink(true).TOTP(false),
			expect: map[string]int{
				"/auth/userpass/login":           passedThrough,
				"/auth/do-reset-password":        passedThrough,
				"/auth/reset-password":           passedThrough,
				"/auth/forget-password":          anonymous,
				"/auth/send-reset-password-link": anonymous,
				"/auth/reset-password-link-sent": anonymous,
				"/auth/2fa/totp/do":              anonymous,
				"/auth/begin":                    anonymous,
				"/auth/callback":                 anonymous,
				"/auth/callback-complete":        anonymous,
			},
		},
		{
			name: "OAuth only",
			b:    withOAuth(New().Secret("test-secret")),
			expect: map[string]int{
				"/auth/userpass/login":    anonymous,
				"/auth/do-reset-password": anonymous,
				"/auth/forget-password":   anonymous,
				"/auth/2fa/totp/do":       anonymous,
				"/auth/begin":             passedThrough,
				"/auth/callback":          passedThrough,
				"/auth/callback-complete": passedThrough,
			},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := c.b.Middleware()(next)
			for path, expect := range c.expect {
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
				if w.Code != expect {
					t.Errorf("GET %s: expect %d, got %d", path, expect, w.Code)
				}
			}
		})
	}
}

// The middleware may be built before the rest of the builder is configured.
func TestMiddlewareSeesSwitchesSetAfterItIsBuilt(t *testing.T) {
	type user struct {
		ID uint
		UserPass
	}
	b := New().Secret("test-secret")
	h := b.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	b.UserModel(&user{})

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/auth/userpass/login", nil))
	if w.Code != http.StatusOK {
		t.Errorf("POST /auth/userpass/login: expect %d, got %d", http.StatusOK, w.Code)
	}
}
