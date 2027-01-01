package web

import (
	"strings"
	"testing"
)

func home(t *testing.T) string {
	t.Helper()

	var b strings.Builder
	if err := Home(HomeView{}).Render(t.Context(), &b); err != nil {
		t.Fatal(err)
	}

	return b.String()
}

func TestTheCSP(t *testing.T) {
	if strings.Contains(CSP, "unsafe") || !strings.Contains(CSP, "sha256-") {
		t.Errorf("the policy is %s", CSP)
	}

	if !strings.Contains(CSP, "connect-src 'self' https://login.mklv.tech;") {
		t.Errorf("the policy does not allow the login host: %s", CSP)
	}
}

// TestTheFrame checks the account menu, and that the About dialog names each
// cookie and links to the legal pages.
func TestTheFrame(t *testing.T) {
	page := home(t)

	for _, want := range []string{
		`data-me="https://login.mklv.tech/api/me"`,
		`data-mk-signout="https://login.mklv.tech/api/logout"`,
		`data-hint="mklv_signed_in"`,
		`href="https://admin.mklv.tech/"`,
		`<a class="mk-about-link" href="/privacy">`,
		`<a class="mk-about-link" href="/terms">`,
		"<code>mklv_session</code>", "<code>mklv_signed_in</code>",
		"<code>mklv_refreshed</code>", "<code>mklv-theme</code>", "<code>mk-account</code>",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %s", want)
		}
	}

	if strings.Contains(page, "kf_") {
		t.Error("the page has a cookie of another domain")
	}
}
