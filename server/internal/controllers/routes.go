package controllers

import (
	"html/template"

	"github.com/sdedovic/wgsltoy/internal/domain"
	"github.com/sdedovic/wgsltoy/internal/server"
)

// Every route the app serves. Handlers and templates build paths from these, so changing one is enough.
var (
	homeRoute     = server.Route("/")
	healthRoute   = server.Route("/health")
	loginRoute    = server.Route("/login")
	logoutRoute   = server.Route("/logout")
	registerRoute = server.Route("/register")
	meRoute       = server.Route("/me")
	// the link in verification emails, which works without a session
	verifyEmailRoute    = server.Route("/verify-email")
	meVerificationRoute = server.Route("/me/verification")
	userRoute           = server.Route("/users/{username}")
	shadersRoute        = server.Route("/shaders")
	shaderRoute         = server.Route("/shaders/{id}")

	// shaders moved under /shaders and the editor onto the shader page, these keep old links working
	legacyShaderRoute       = server.Route("/shader/{id}")
	legacyShaderEditorRoute = server.Route("/shader/{id}/edit")
)

func shaderPath(id domain.ShaderID) string {
	return shaderRoute.Path(string(id))
}

func userPath(username domain.Username) string {
	return userRoute.Path(string(username))
}

// VerificationLink builds the links in verification emails. The token goes in the fragment, which
// browsers never send to the server, so it stays out of logs and away from scanners that only fetch.
func VerificationLink(siteURL string) domain.VerificationLink {
	return func(token string) string {
		return siteURL + verifyEmailRoute.Path() + "#" + token
	}
}

// URLFuncs build paths in templates, e.g. {{shaderURL .ID}}.
func URLFuncs() template.FuncMap {
	return template.FuncMap{
		"homeURL":           homeRoute.Path,
		"loginURL":          loginRoute.Path,
		"logoutURL":         logoutRoute.Path,
		"registerURL":       registerRoute.Path,
		"meURL":             meRoute.Path,
		"verifyEmailURL":    verifyEmailRoute.Path,
		"meVerificationURL": meVerificationRoute.Path,
		"userURL":           userPath,
		"shadersURL":        shadersRoute.Path,
		"shaderURL":         shaderPath,
	}
}
