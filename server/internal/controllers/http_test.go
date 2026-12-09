package controllers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
	"go.uber.org/zap"

	"github.com/sdedovic/wgsltoy/internal/domain"
	"github.com/sdedovic/wgsltoy/internal/server"
	"github.com/sdedovic/wgsltoy/internal/views"
)

// These tests send requests through the whole handler, with the services mocked, and check only what a
// client sees: the status and where it's redirected. What the services do is tested in domain.

type services struct {
	users         *domain.MockUserService
	auth          *domain.MockAuthService
	verifications *domain.MockVerificationService
	shaders       *domain.MockShaderService
}

const shaderID = "11111111-2222-3333-4444-555555555555"

var someone = domain.User{ID: "99999999-8888-7777-6666-555555555555", Username: "someone", Email: "someone@wgsltoy.com", EmailVerification: domain.EmailVerificationPending}

var someShader = domain.Shader{ShaderSummary: domain.ShaderSummary{ID: shaderID, Name: "a shader"}, Content: "fn mainImage() {}"}

func newHandler(t *testing.T) (http.Handler, services) {
	t.Helper()
	ctrl := gomock.NewController(t)
	s := services{
		users:         domain.NewMockUserService(ctrl),
		auth:          domain.NewMockAuthService(ctrl),
		verifications: domain.NewMockVerificationService(ctrl),
		shaders:       domain.NewMockShaderService(ctrl),
	}
	// the "signed-in" session is someone's, any other is unknown
	s.auth.EXPECT().Authenticate(gomock.Any(), "signed-in").Return(domain.Principal{User: someone}, nil).AnyTimes()

	tmpl, err := views.NewTemplates("../../../web/templates", views.NewDevVite("http://localhost:5173"), URLFuncs(), false)
	if err != nil {
		t.Fatal(err)
	}
	handler := server.NewHandler(zap.NewNop(), server.NewAuthMiddleware(s.auth), []server.Controller{
		NewHealthController(),
		NewAuthController(s.users, s.auth, s.verifications, tmpl, zap.NewNop()),
		NewUserController(s.users, s.verifications, tmpl),
		NewShaderController(s.shaders, tmpl),
	})
	return handler, s
}

type request struct {
	method   string
	path     string
	body     string // form fields, sent as JSON to an API client
	api      bool   // asks for JSON, like the frontend's fetch calls, instead of HTML like a browser
	signedIn bool
}

func (r request) send(handler http.Handler) *httptest.ResponseRecorder {
	var req *http.Request
	if r.api {
		req = httptest.NewRequest(r.method, r.path, strings.NewReader(formToJSON(r.body)))
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
		req.Header.Set("Accept", "text/html")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if r.signedIn {
		req.AddCookie(&http.Cookie{Name: "session", Value: "signed-in"})
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

// formToJSON turns "a=1&b=2" into {"a":"1","b":"2"}. The tests only send simple values.
func formToJSON(form string) string {
	if form == "" {
		return "{}"
	}
	var fields []string
	for _, pair := range strings.Split(form, "&") {
		name, value, _ := strings.Cut(pair, "=")
		fields = append(fields, `"`+name+`":"`+value+`"`)
	}
	return "{" + strings.Join(fields, ",") + "}"
}

type httpCase struct {
	name     string
	request  request
	given    func(s services)
	status   int
	location string
}

func runHTTPCases(t *testing.T, cases []httpCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler, s := newHandler(t)
			if tc.given != nil {
				tc.given(s)
			}
			w := tc.request.send(handler)
			assert.Equal(t, tc.status, w.Code)
			assert.Equal(t, tc.location, w.Header().Get("Location"))
		})
	}
}

func TestHTTP_Health(t *testing.T) {
	runHTTPCases(t, []httpCase{
		{name: "is up", request: request{method: "GET", path: "/health"}, status: http.StatusOK},
	})
}

func TestHTTP_Auth(t *testing.T) {
	login := func(err error) func(s services) {
		return func(s services) {
			s.auth.EXPECT().Login(gomock.Any(), gomock.Any(), gomock.Any()).
				Return(domain.Session{ID: "new", ExpiresAt: time.Now().Add(time.Hour)}, err)
		}
	}
	register := func(err error) func(s services) {
		return func(s services) {
			s.users.EXPECT().Register(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(err)
		}
	}

	runHTTPCases(t, []httpCase{
		{name: "login page", request: request{method: "GET", path: "/login"}, status: http.StatusOK},
		{name: "login page has no JSON", request: request{method: "GET", path: "/login", api: true}, status: http.StatusNotAcceptable},
		{name: "logging in goes home", request: request{method: "POST", path: "/login", body: "username=someone&password=pw"},
			given: login(nil), status: http.StatusSeeOther, location: "/"},
		{name: "logging in from the API", request: request{method: "POST", path: "/login", body: "username=someone&password=pw", api: true},
			given: login(nil), status: http.StatusNoContent},
		{name: "wrong password shows the form again", request: request{method: "POST", path: "/login", body: "username=someone&password=no"},
			given: login(domain.ErrBadLogin), status: http.StatusUnauthorized},
		{name: "wrong password from the API", request: request{method: "POST", path: "/login", body: "username=someone&password=no", api: true},
			given: login(domain.ErrBadLogin), status: http.StatusUnauthorized},

		{name: "logging out goes to login", request: request{method: "POST", path: "/logout", signedIn: true},
			given:  func(s services) { s.auth.EXPECT().Logout(gomock.Any(), gomock.Any()).Return(nil) },
			status: http.StatusSeeOther, location: "/login"},

		{name: "register page", request: request{method: "GET", path: "/register"}, status: http.StatusOK},
		{name: "registering goes to login", request: request{method: "POST", path: "/register", body: "username=someone"},
			given: register(nil), status: http.StatusSeeOther, location: "/login?notice=registered"},
		{name: "registering from the API", request: request{method: "POST", path: "/register", body: "username=someone", api: true},
			given: register(nil), status: http.StatusCreated, location: "/users/someone"},
		{name: "taken username shows the form again", request: request{method: "POST", path: "/register", body: "username=someone"},
			given: register(domain.ErrUsernameTaken), status: http.StatusConflict},
		{name: "invalid fields from the API", request: request{method: "POST", path: "/register", api: true},
			given: register(domain.NewValidationError("username", "bad")), status: http.StatusUnprocessableEntity},
	})
}

func TestHTTP_VerifyEmail(t *testing.T) {
	confirm := func(err error) func(s services) {
		return func(s services) { s.verifications.EXPECT().Confirm(gomock.Any(), gomock.Any()).Return(err) }
	}
	resend := func(err error) func(s services) {
		return func(s services) { s.verifications.EXPECT().Request(gomock.Any()).Return(err) }
	}

	runHTTPCases(t, []httpCase{
		{name: "verify page", request: request{method: "GET", path: "/verify-email"}, status: http.StatusOK},
		{name: "verify page signed in", request: request{method: "GET", path: "/verify-email", signedIn: true}, status: http.StatusOK},
		{name: "verifying from the page", request: request{method: "POST", path: "/verify-email", body: "token=t", api: true},
			given: confirm(nil), status: http.StatusNoContent},
		{name: "verifying signed out goes to login", request: request{method: "POST", path: "/verify-email", body: "token=t"},
			given: confirm(nil), status: http.StatusSeeOther, location: "/login?notice=verified"},
		{name: "verifying signed in goes to the account", request: request{method: "POST", path: "/verify-email", body: "token=t", signedIn: true},
			given: confirm(nil), status: http.StatusSeeOther, location: "/me"},
		{name: "invalid or expired link", request: request{method: "POST", path: "/verify-email", body: "token=t", api: true},
			given: confirm(domain.ErrVerificationInvalid), status: http.StatusBadRequest},
		{name: "already verified", request: request{method: "POST", path: "/verify-email", body: "token=t", api: true},
			given: confirm(domain.ErrAlreadyVerified), status: http.StatusConflict},

		{name: "resending", request: request{method: "POST", path: "/me/verification", api: true, signedIn: true},
			given: resend(nil), status: http.StatusNoContent},
		{name: "resending from a form goes back to the account", request: request{method: "POST", path: "/me/verification", signedIn: true},
			given: resend(nil), status: http.StatusSeeOther, location: "/me?verification=sent"},
		{name: "resending too often", request: request{method: "POST", path: "/me/verification", api: true, signedIn: true},
			given: resend(domain.ErrTooManyVerifications), status: http.StatusTooManyRequests},
		{name: "resending when verified", request: request{method: "POST", path: "/me/verification", api: true, signedIn: true},
			given: resend(domain.ErrAlreadyVerified), status: http.StatusConflict},
		{name: "resending signed out", request: request{method: "POST", path: "/me/verification", api: true},
			given: resend(domain.ErrUnauthorized), status: http.StatusUnauthorized},
	})
}

func TestHTTP_Users(t *testing.T) {
	current := func(err error) func(s services) {
		return func(s services) { s.users.EXPECT().GetCurrent(gomock.Any()).Return(someone, err) }
	}

	runHTTPCases(t, []httpCase{
		{name: "account page", request: request{method: "GET", path: "/me", signedIn: true}, given: current(nil), status: http.StatusOK},
		{name: "account from the API", request: request{method: "GET", path: "/me", api: true, signedIn: true}, given: current(nil), status: http.StatusOK},
		{name: "account signed out goes to login", request: request{method: "GET", path: "/me"},
			given: current(domain.ErrUnauthorized), status: http.StatusSeeOther, location: "/login"},
		{name: "account signed out from the API", request: request{method: "GET", path: "/me", api: true},
			given: current(domain.ErrUnauthorized), status: http.StatusUnauthorized},

		{name: "updating the account", request: request{method: "PUT", path: "/me", body: "username=someone", api: true, signedIn: true},
			given:  func(s services) { s.users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(someone, nil) },
			status: http.StatusOK},
		{name: "taken email", request: request{method: "PUT", path: "/me", body: "email=taken", api: true, signedIn: true},
			given: func(s services) {
				s.users.EXPECT().Update(gomock.Any(), gomock.Any()).Return(domain.User{}, domain.ErrEmailTaken)
			},
			status: http.StatusConflict},

		{name: "deleting the account", request: request{method: "DELETE", path: "/me", api: true, signedIn: true},
			given:  func(s services) { s.users.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil) },
			status: http.StatusNoContent},
		{name: "deleting with an unknown shader choice", request: request{method: "DELETE", path: "/me?shaderDisposition=nope", api: true, signedIn: true},
			status: http.StatusUnprocessableEntity},

		{name: "profile", request: request{method: "GET", path: "/users/someone"},
			given: func(s services) {
				s.users.EXPECT().GetProfile(gomock.Any(), gomock.Any()).Return(someone.ProfileFor(domain.Principal{}), nil)
			},
			status: http.StatusOK},
		{name: "unknown profile", request: request{method: "GET", path: "/users/nobody", api: true},
			given: func(s services) {
				s.users.EXPECT().GetProfile(gomock.Any(), gomock.Any()).Return(domain.Profile{}, domain.ErrNotFound)
			},
			status: http.StatusNotFound},
	})
}

func TestHTTP_Shaders(t *testing.T) {
	gallery := func(s services) {
		s.shaders.EXPECT().ListPublic(gomock.Any()).Return([]domain.ShaderSummary{someShader.ShaderSummary}, nil)
		s.shaders.EXPECT().ListRandomPublic(gomock.Any(), gomock.Any()).Return([]domain.Shader{someShader}, nil).AnyTimes()
	}
	get := func(err error) func(s services) {
		return func(s services) { s.shaders.EXPECT().Get(gomock.Any(), gomock.Any()).Return(someShader, err) }
	}

	runHTTPCases(t, []httpCase{
		{name: "gallery", request: request{method: "GET", path: "/"}, given: gallery, status: http.StatusOK},
		{name: "gallery from the API", request: request{method: "GET", path: "/", api: true}, given: gallery, status: http.StatusOK},

		{name: "shader page", request: request{method: "GET", path: "/shaders/" + shaderID}, given: get(nil), status: http.StatusOK},
		{name: "shader from the API", request: request{method: "GET", path: "/shaders/" + shaderID, api: true}, given: get(nil), status: http.StatusOK},
		{name: "unknown shader", request: request{method: "GET", path: "/shaders/" + shaderID, api: true}, given: get(domain.ErrNotFound), status: http.StatusNotFound},
		{name: "malformed shader id", request: request{method: "GET", path: "/shaders/nope", api: true}, status: http.StatusNotFound},
		{name: "old shader link", request: request{method: "GET", path: "/shader/" + shaderID}, status: http.StatusFound, location: "/shaders/" + shaderID},

		{name: "creating goes to the shader", request: request{method: "POST", path: "/shaders", body: "name=a", signedIn: true},
			given:  func(s services) { s.shaders.EXPECT().Create(gomock.Any(), gomock.Any()).Return(someShader, nil) },
			status: http.StatusSeeOther, location: "/shaders/" + shaderID},
		{name: "creating from the API", request: request{method: "POST", path: "/shaders", body: "name=a", api: true, signedIn: true},
			given:  func(s services) { s.shaders.EXPECT().Create(gomock.Any(), gomock.Any()).Return(someShader, nil) },
			status: http.StatusCreated, location: "/shaders/" + shaderID},
		{name: "creating signed out", request: request{method: "POST", path: "/shaders", body: "name=a", api: true},
			given: func(s services) {
				s.shaders.EXPECT().Create(gomock.Any(), gomock.Any()).Return(domain.Shader{}, domain.ErrUnauthorized)
			},
			status: http.StatusUnauthorized},

		{name: "updating", request: request{method: "PUT", path: "/shaders/" + shaderID, body: "name=a", api: true, signedIn: true},
			given: func(s services) {
				s.shaders.EXPECT().Update(gomock.Any(), gomock.Any(), gomock.Any()).Return(someShader, nil)
			},
			status: http.StatusOK},
		{name: "deleting", request: request{method: "DELETE", path: "/shaders/" + shaderID, api: true, signedIn: true},
			given:  func(s services) { s.shaders.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil) },
			status: http.StatusNoContent},
		{name: "deleting from a form goes home", request: request{method: "DELETE", path: "/shaders/" + shaderID, signedIn: true},
			given:  func(s services) { s.shaders.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil) },
			status: http.StatusSeeOther, location: "/"},
	})
}
