package controllers

import (
	"errors"
	"net/http"

	"go.uber.org/zap"

	"github.com/sdedovic/wgsltoy/internal/domain"
	"github.com/sdedovic/wgsltoy/internal/server"
	"github.com/sdedovic/wgsltoy/internal/views"
)

type AuthController struct {
	users         domain.UserService
	auth          domain.AuthService
	verifications domain.VerificationService
	tmpl          *views.Templates
	log           *zap.Logger
}

func NewAuthController(users domain.UserService, auth domain.AuthService, verifications domain.VerificationService, tmpl *views.Templates, log *zap.Logger) *AuthController {
	return &AuthController{users, auth, verifications, tmpl, log}
}

func (c *AuthController) Register(router *server.Router) {
	router.Handle("GET", loginRoute, server.Handle(c.loginPage))
	router.Handle("POST", loginRoute, server.Handle(c.login))
	router.Handle("POST", logoutRoute, server.Handle(c.logout))
	router.Handle("GET", registerRoute, server.Handle(c.registerPage))
	router.Handle("POST", registerRoute, server.Handle(c.register))
	router.Handle("GET", verifyEmailRoute, server.Handle(c.verifyEmailPage))
	router.Handle("POST", verifyEmailRoute, server.Handle(c.verifyEmail))
}

type loginPageData struct {
	Principal *domain.Principal
	Error     string
	Notice    string
}

// Notices the login page shows, picked by its ?notice= query, so other pages can redirect to it with one.
var loginNotices = map[string]string{
	"registered": "Account created. Check your inbox to verify your email, then log in.",
	"verified":   "Email verified. Log in to continue.",
}

type verifyEmailPageData struct {
	Principal *domain.Principal
}

type registerPageData struct {
	Principal *domain.Principal
	Error     string
}

// The login and register pages are only forms, so have no JSON to offer.
//
// @Summary		Login page
// @Description	Only HTML.
// @Tags			auth
// @Produce		html,json
// @Success		200	{string}	string	"The login page"
// @Failure		406	{object}	server.ErrorResponse
// @Router			/login [get]
func (c *AuthController) loginPage(w http.ResponseWriter, r *http.Request) error {
	if server.WantsJSON(r) {
		return server.ErrNotAcceptable
	}
	return server.WriteHTML(w, http.StatusOK, c.tmpl.Login, loginPageData{Notice: loginNotices[r.URL.Query().Get("notice")]})
}

// @Summary		Sign in
// @Description	Sets the session cookie.
// @Tags			auth
// @Accept			json,x-www-form-urlencoded,mpfd
// @Produce		json
// @Param			credentials	body	loginDTO	true	"Credentials"
// @Success		204
// @Header			204	{string}	Set-Cookie	"The session cookie"
// @Failure		400	{object}	server.ErrorResponse
// @Failure		401	{object}	server.ErrorResponse	"The username or password is wrong"
// @Failure		415	{object}	server.ErrorResponse
// @Failure		422	{object}	server.ErrorResponse
// @Router			/login [post]
func (c *AuthController) login(w http.ResponseWriter, r *http.Request) error {
	var req loginDTO
	if err := server.Decode(r, &req); err != nil {
		return err
	}

	session, err := c.auth.Login(r.Context(), req.Username, req.Password)
	if err != nil {
		return server.WriteFormError(w, r, err, c.tmpl.Login, func(message string) any {
			return loginPageData{Error: message}
		})
	}

	server.SetSessionCookie(w, string(session.ID), session.ExpiresAt)
	if server.WantsJSON(r) {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	http.Redirect(w, r, homeRoute.Path(), http.StatusSeeOther)
	return nil
}

// @Summary		Sign out
// @Description	Ends the session and clears its cookie. Signing out without a session is fine too.
// @Tags			auth
// @Produce		json
// @Success		204
// @Router			/logout [post]
func (c *AuthController) logout(w http.ResponseWriter, r *http.Request) error {
	if cookie, err := r.Cookie("session"); err == nil {
		_ = c.auth.Logout(r.Context(), domain.SessionID(cookie.Value))
	}
	server.ClearSessionCookie(w)
	if server.WantsJSON(r) {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	http.Redirect(w, r, loginRoute.Path(), http.StatusSeeOther)
	return nil
}

// @Summary		Register page
// @Description	Only HTML.
// @Tags			auth
// @Produce		html,json
// @Success		200	{string}	string	"The register page"
// @Failure		406	{object}	server.ErrorResponse
// @Router			/register [get]
func (c *AuthController) registerPage(w http.ResponseWriter, r *http.Request) error {
	if server.WantsJSON(r) {
		return server.ErrNotAcceptable
	}
	return server.WriteHTML(w, http.StatusOK, c.tmpl.Register, registerPageData{})
}

// @Summary		Create an account
// @Description	The account starts with an unverified email, and isn't signed in. Needs the invite code, when one is configured.
// @Tags			auth
// @Accept			json,x-www-form-urlencoded,mpfd
// @Produce		json
// @Param			account	body	registerDTO	true	"The new account"
// @Success		201
// @Header			201	{string}	Location	"The new user's profile URL"
// @Failure		400	{object}	server.ErrorResponse
// @Failure		409	{object}	server.ErrorResponse	"The username or email is taken"
// @Failure		415	{object}	server.ErrorResponse
// @Failure		422	{object}	server.ErrorResponse
// @Router			/register [post]
func (c *AuthController) register(w http.ResponseWriter, r *http.Request) error {
	var req registerDTO
	if err := server.Decode(r, &req); err != nil {
		return err
	}

	err := c.users.Register(r.Context(), req.Username, req.Email, req.Password, req.InviteCode)
	if err != nil {
		if errors.Is(err, domain.ErrUsernameBanned) {
			c.log.Warn("banned username attempted", zap.String("username", req.Username))
		}
		return server.WriteFormError(w, r, err, c.tmpl.Register, func(message string) any {
			return registerPageData{Error: message}
		})
	}

	if server.WantsJSON(r) {
		w.Header().Set("Location", userPath(domain.Username(req.Username)))
		w.WriteHeader(http.StatusCreated)
		return nil
	}
	http.Redirect(w, r, loginRoute.Path()+"?notice=registered", http.StatusSeeOther)
	return nil
}

// The link in a verification email opens this page, with the token in the URL's fragment. The page's
// script reads it, and sends it to POST /verify-email when the verify button is pressed.
//
// @Summary		Verify email page
// @Description	Only HTML.
// @Tags			auth
// @Produce		html,json
// @Success		200	{string}	string	"The verify email page"
// @Failure		406	{object}	server.ErrorResponse
// @Router			/verify-email [get]
func (c *AuthController) verifyEmailPage(w http.ResponseWriter, r *http.Request) error {
	if server.WantsJSON(r) {
		return server.ErrNotAcceptable
	}
	return server.WriteHTML(w, http.StatusOK, c.tmpl.VerifyEmail, verifyEmailPageData{Principal: principalPtr(r)})
}

// @Summary		Verify an email
// @Description	Marks the email a verification link was sent to as verified. Needs no session, and doesn't
// @Description	sign in. A link is used once, expires after 24 hours, and stops working when the email changes.
// @Tags			auth
// @Accept			json,x-www-form-urlencoded,mpfd
// @Produce		json
// @Param			token	body	verifyEmailDTO	true	"The token from the link's fragment"
// @Success		204
// @Failure		400	{object}	server.ErrorResponse	"The link is invalid or has expired"
// @Failure		409	{object}	server.ErrorResponse	"The email is already verified"
// @Failure		415	{object}	server.ErrorResponse
// @Failure		422	{object}	server.ErrorResponse
// @Router			/verify-email [post]
func (c *AuthController) verifyEmail(w http.ResponseWriter, r *http.Request) error {
	var req verifyEmailDTO
	if err := server.Decode(r, &req); err != nil {
		return err
	}
	if err := c.verifications.Confirm(r.Context(), req.Token); err != nil {
		return err
	}

	if server.WantsJSON(r) {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	if principalPtr(r) != nil {
		http.Redirect(w, r, meRoute.Path(), http.StatusSeeOther)
		return nil
	}
	http.Redirect(w, r, loginRoute.Path()+"?notice=verified", http.StatusSeeOther)
	return nil
}
