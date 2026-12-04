// Package mail sends the app's emails, implementing domain.Mailer.
package mail

import (
	"bytes"
	"fmt"
	htmltemplate "html/template"
	"path/filepath"
	texttemplate "text/template"
)

const verificationSubject = "Verify your email for WGSL Toy"

// message is a rendered email, with an HTML part and a plain text part for clients that don't render HTML.
type message struct {
	Subject string
	HTML    string
	Text    string
}

type verificationData struct {
	SiteURL  string
	Username string
	Link     string
}

// Templates are the emails in templates/mail/, each an .html and a .txt file.
type Templates struct {
	verificationHTML *htmltemplate.Template
	verificationText *texttemplate.Template
	siteURL          string
}

// NewTemplates parses the emails in dir, which link to siteURL.
func NewTemplates(dir, siteURL string) (*Templates, error) {
	html, err := htmltemplate.New("").Option("missingkey=error").ParseFiles(filepath.Join(dir, "verify-email.html"))
	if err != nil {
		return nil, fmt.Errorf("parsing verify-email.html: %w", err)
	}
	text, err := texttemplate.New("").Option("missingkey=error").ParseFiles(filepath.Join(dir, "verify-email.txt"))
	if err != nil {
		return nil, fmt.Errorf("parsing verify-email.txt: %w", err)
	}
	return &Templates{html, text, siteURL}, nil
}

func (t *Templates) verification(username, link string) (message, error) {
	data := verificationData{SiteURL: t.siteURL, Username: username, Link: link}
	var html, text bytes.Buffer
	if err := t.verificationHTML.ExecuteTemplate(&html, "verify-email.html", data); err != nil {
		return message{}, err
	}
	if err := t.verificationText.ExecuteTemplate(&text, "verify-email.txt", data); err != nil {
		return message{}, err
	}
	return message{verificationSubject, html.String(), text.String()}, nil
}
