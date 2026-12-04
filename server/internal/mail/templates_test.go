package mail

import (
	"strings"
	"testing"
)

func TestTemplates_Verification(t *testing.T) {
	tmpl, err := NewTemplates("../../../web/templates/mail", "https://wgsltoy.com")
	if err != nil {
		t.Fatal(err)
	}

	link := "https://wgsltoy.com/verify-email#abc_-123"
	msg, err := tmpl.verification("<someone>", link)
	if err != nil {
		t.Fatal(err)
	}

	if msg.Subject != "Verify your email for WGSL Toy" {
		t.Errorf("unexpected subject %q", msg.Subject)
	}
	for name, body := range map[string]string{"html": msg.HTML, "text": msg.Text} {
		if !strings.Contains(body, link) {
			t.Errorf("%s part is missing the link", name)
		}
	}
	if !strings.Contains(msg.HTML, "&lt;someone&gt;") {
		t.Error("html part should escape the username")
	}
	if strings.Contains(msg.HTML, "<!--") {
		t.Error("html part should drop template comments")
	}
}
