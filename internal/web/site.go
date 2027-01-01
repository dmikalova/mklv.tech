// Package web holds the pages of mklv.tech, their frame and the static files.
package web

import (
	"embed"
	"io/fs"
	"strings"

	"github.com/dmikalova/login/client"
	"github.com/dmikalova/mklv-ui/assets"
	"github.com/dmikalova/mklv-ui/icons"
	"github.com/dmikalova/mklv-ui/layout"
	"github.com/dmikalova/mklv-ui/legal"
	"github.com/dmikalova/mklv-ui/static"
	"github.com/dmikalova/mklv-ui/theme"
)

//go:embed static
var embedded embed.FS

// Domain is the domain of the login service for this site. It gives the login
// host and the names of the cookies.
const Domain = client.MklvTech

// Origin is where the pages live.
const Origin = "https://" + string(Domain)

// Site is the frame of every page. A theme below the contrast minimums stops
// the tests of this package.
var Site = must(newSite())

// CSP is the Content-Security-Policy of every response. A page loads only the
// avatar images from another host.
var CSP = must(policy(Site))

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}

	return v
}

func newSite() (*layout.Site, error) {
	own, err := fs.Sub(embedded, "static")
	if err != nil {
		return nil, err
	}

	bundle, err := theme.NewBundle(theme.Config{
		Cookie: theme.Cookie{Name: themeCookie, Domain: string(Domain)},
	})
	if err != nil {
		return nil, err
	}

	login := Domain.LoginURL()

	return &layout.Site{
		Name:        string(Domain),
		Title:       string(Domain),
		Description: tagline,
		Origin:      Origin,
		SiteName:    string(Domain),
		Parent:      layout.Link{URL: "/", Label: string(Domain)},
		Files: static.New(
			own,
			static.Mount(assets.Prefix, assets.FS),
			bundle.Mount(),
		),
		Theme:  bundle,
		Styles: []string{"css/app.css"},
		Account: &layout.Account{
			Me:      login + "/api/me",
			Refresh: login + "/refresh",
			SignIn:  login + "/?return=",
			SignOut: login + "/api/logout",
			Hint:    Domain.SignedInCookie(),
			Admin:   "https://admin.mklv.tech/",
		},
		About: layout.About{
			Intro:   about(),
			Privacy: privacy(),
			Source: layout.Link{
				URL:   "https://github.com/dmikalova/mklv.tech",
				Label: "Source code",
			},
			Links: []layout.Link{
				{URL: legal.PrivacyPath, Label: "Privacy policy", Icon: icons.Shield},
				{URL: legal.TermsPath, Label: "Terms of use", Icon: icons.Document},
			},
		},
	}, nil
}

// privacy is the short form of the policy for this site only.
func privacy() layout.Privacy {
	return layout.Privacy{
		Cookies: []layout.Entry{
			{Name: Domain.SessionCookie(), Purpose: "keeps you signed in", Lifetime: "1 year"},
			{
				Name:     Domain.SignedInCookie(),
				Purpose:  "marks that you are signed in",
				Lifetime: "1 year",
			},
			{
				Name:     Domain.RefreshedCookie(),
				Purpose:  "stops a redirect loop",
				Lifetime: "30 seconds",
			},
			{Name: themeCookie, Purpose: "keeps the theme", Lifetime: "1 year"},
			{
				Name:     themeCookie + "-mode",
				Purpose:  "keeps the dark or light mode",
				Lifetime: "1 year",
			},
		},
		Storage: []layout.Entry{{
			Name:     "mk-account",
			Purpose:  "shows your name and avatar at once",
			Lifetime: "until you sign out",
		}},
		Server: []string{
			"The request log has your IP address and your browser type for up to 30 days.",
		},
		Statement: "This site does not track you.",
	}
}

// policy allows the login host for the account menu. The pages have no form.
func policy(s *layout.Site) (string, error) {
	scripts, styles, err := s.InlineHashes()
	if err != nil {
		return "", err
	}

	return strings.Join([]string{
		"default-src 'none'",
		"script-src 'self' " + strings.Join(scripts, " "),
		"style-src 'self' " + strings.Join(styles, " "),
		"img-src 'self' data: " + client.ImageBase,
		"font-src 'self'",
		"connect-src 'self' " + Domain.LoginURL(),
		"form-action 'self'",
		"base-uri 'none'",
		"frame-ancestors 'none'",
	}, "; "), nil
}
