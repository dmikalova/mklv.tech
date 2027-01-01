package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dmikalova/login/client"

	"github.com/dmikalova/mklv.tech/internal/warm"
)

// loginKey signs the tokens of the tests in place of the login service.
var loginPublic, loginKey = newKey()

func newKey() (ed25519.PublicKey, ed25519.PrivateKey) {
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}

	return public, key
}

// session is the cookie of a user of the login service. edit changes the
// claims.
func session(t *testing.T, edit func(c *client.Claims)) *http.Cookie {
	t.Helper()

	now := time.Now()
	c := &client.Claims{
		Issuer:   client.MklvTech.LoginURL(),
		Audience: client.MklvTech.Audience(),
		Subject:  "u1",
		Session:  "s1",
		IssuedAt: now.Unix(),
		Expires:  now.Add(15 * time.Minute).Unix(),
		AuthTime: now.Unix(),
	}
	edit(c)

	token, err := client.Sign(loginKey, "k1", c)
	if err != nil {
		t.Fatal(err)
	}

	return &http.Cookie{Name: client.MklvTech.SessionCookie(), Value: token}
}

// fakeWarmer gives fixed results.
type fakeWarmer struct {
	results []warm.Result
	err     error
}

func (f fakeWarmer) Warm(context.Context) ([]warm.Result, error) { return f.results, f.err }

// site is the whole server, with its log.
type site struct {
	handler http.Handler
	log     *strings.Builder
}

func newSite(w Warmer) site {
	log := &strings.Builder{}

	return site{log: log, handler: New(Options{
		Warmer:    w,
		LoginKeys: client.StaticKeys{"k1": loginPublic},
		Logger:    slog.New(slog.NewJSONHandler(log, nil)),
	})}
}

// send sends a page load of a browser, or another method without an origin.
func (s site) send(route string, c *http.Cookie) *httptest.ResponseRecorder {
	method, path, _ := strings.Cut(route, " ")
	r := httptest.NewRequest(method, "https://mklv.tech"+path, nil)

	if method == http.MethodGet {
		r.Header.Set("Sec-Fetch-Mode", "navigate")
	}

	if c != nil {
		r.AddCookie(c)
	}

	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)

	return w
}

func TestHealth(t *testing.T) {
	w := newSite(nil).send("GET /health", nil)
	if w.Code != http.StatusOK || w.Body.String() != "OK" {
		t.Errorf("the health is %d %q", w.Code, w.Body)
	}

	if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
		t.Errorf("the type is %q", got)
	}
}

func TestRobotsBlocksAICrawlers(t *testing.T) {
	w := newSite(nil).send("GET /robots.txt", nil)
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("robots.txt is %d %q", w.Code, w.Header().Get("Content-Type"))
	}

	has(
		t,
		w.Body.String(),
		"User-agent: GPTBot",
		"User-agent: ClaudeBot",
		"Content-Signal: search=yes",
	)
}

func has(t *testing.T, page string, texts ...string) {
	t.Helper()

	for _, s := range texts {
		if !strings.Contains(page, s) {
			t.Errorf("the page has no %q", s)
		}
	}
}

func hasNot(t *testing.T, page string, texts ...string) {
	t.Helper()

	for _, s := range texts {
		if strings.Contains(page, s) {
			t.Errorf("the page has %q", s)
		}
	}
}

func TestWarmGivesASummary(t *testing.T) {
	ms := int64(12)
	s := newSite(fakeWarmer{results: []warm.Result{
		{Service: "ok", URL: "https://ok.test/health", Status: warm.OK, LatencyMs: &ms},
		{Service: "bad", URL: "https://bad.test/health", Status: warm.Failed, Error: "a <b> & c"},
	}})

	w := s.send("POST /api/warm", nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("the answer is %d %q", w.Code, w.Header().Get("Content-Type"))
	}

	body := w.Body.String()

	stamp, rest, _ := strings.Cut(strings.TrimPrefix(body, `{"timestamp":"`), `"`)
	if _, err := time.Parse("2006-01-02T15:04:05.000Z", stamp); err != nil {
		t.Errorf("the timestamp is %q", stamp)
	}

	const want = `,"total":2,"success":1,"failed":1,"services":[` +
		`{"service":"ok","url":"https://ok.test/health","status":"ok","latencyMs":12},` +
		`{"service":"bad","url":"https://bad.test/health","status":"error","error":"a <b> & c"}]}`
	if rest != want {
		t.Errorf("the answer is %s", body)
	}

	has(t, s.log.String(), "Warming complete")
}

func TestWarmWithoutServicesGivesAList(t *testing.T) {
	w := newSite(fakeWarmer{results: []warm.Result{}}).send("POST /api/warm", nil)
	has(t, w.Body.String(), `"total":0,"success":0,"failed":0,"services":[]}`)
}

// TestWarmFails gives a 500 with no detail, so Cloud Scheduler records a
// failed job.
func TestWarmFails(t *testing.T) {
	s := newSite(fakeWarmer{err: errors.New("the token is not there")})

	w := s.send("POST /api/warm", nil)
	if w.Code != http.StatusInternalServerError || w.Body.String() != "Internal Server Error" {
		t.Errorf("the answer is %d %q", w.Code, w.Body)
	}

	has(t, s.log.String(), "the token is not there", `"level":"ERROR"`)
}

// TestWarmHasNoLimit sends more requests than the limit of an address.
func TestWarmHasNoLimit(t *testing.T) {
	s := newSite(fakeWarmer{results: []warm.Result{}})

	limited := false

	for range 2000 {
		if w := s.send("POST /api/warm", nil); w.Code != http.StatusOK {
			t.Fatalf("a request gets %d", w.Code)
		}

		limited = limited || s.send("GET /terms", nil).Code == http.StatusTooManyRequests
	}

	if !limited {
		t.Error("the pages have no limit")
	}
}

func TestWarmNeedsPost(t *testing.T) {
	s := newSite(fakeWarmer{err: errors.New("called")})
	if w := s.send("GET /api/warm", nil); w.Code != http.StatusNotFound {
		t.Errorf("GET gives %d", w.Code)
	}

	hasNot(t, s.log.String(), "called")
}

const (
	tasksURL  = "https://tasks.mklv.tech"
	signInURL = `https://login.mklv.tech/?return=https%3A%2F%2Fmklv.tech%2F"`
	toolsHead = "Your tools"
)

func TestHomeSignedOut(t *testing.T) {
	w := newSite(nil).send("GET /", nil)
	if w.Code != http.StatusOK {
		t.Errorf("the home page is %d", w.Code)
	}

	page := w.Body.String()
	has(t, page,
		`<h1 class="name">mklv.tech</h1>`,
		`href="https://github.com/dmikalova"`,
		`href="https://keyforge.cards"`,
		`href="`+signInURL,
		`href="/privacy"`, `href="/terms"`,
		`<link rel="canonical" href="https://mklv.tech/">`,
	)
	hasNot(t, page, tasksURL, toolsHead, "unsubscribe")
	isPrivate(t, w)
}

func isPrivate(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()

	if got := w.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("the cache rule is %q", got)
	}
}

func TestHomeShowsTheToolsOfTheRoles(t *testing.T) {
	for name, tc := range map[string]struct {
		edit  func(c *client.Claims)
		tasks bool
	}{
		"role":    {func(c *client.Claims) { c.Roles = []string{client.RoleTasksUser} }, true},
		"no role": {func(*client.Claims) {}, false},
		"another role": {
			func(c *client.Claims) { c.Roles = client.DiscordRoles },
			false,
		},
		// The login service puts the roles of an admin in the token, so the
		// flag alone gives nothing.
		"admin flag": {func(c *client.Claims) { c.Admin = true }, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSite(nil).send("GET /", session(t, tc.edit))
			page := w.Body.String()

			if got := strings.Contains(page, `href="`+tasksURL+`"`); got != tc.tasks {
				t.Errorf("the page shows Tasks: %t", got)
			}

			if got := strings.Contains(page, toolsHead); got != tc.tasks {
				t.Errorf("the page shows the heading: %t", got)
			}

			if got := strings.Contains(page, "no access to a tool"); got == tc.tasks {
				t.Errorf("the page says that there is no tool: %t", got)
			}

			hasNot(t, page, `class="mk-button mk-primary sign-in"`)
			has(t, page, `href="https://github.com/dmikalova"`, `href="https://keyforge.cards"`)
			isPrivate(t, w)
		})
	}
}

// TestAnotherTokenIsSignedOut sends tokens that are not a session of mklv.tech.
func TestAnotherTokenIsSignedOut(t *testing.T) {
	role := func(c *client.Claims) { c.Roles = []string{client.RoleTasksUser} }
	other := session(t, func(c *client.Claims) {
		role(c)
		c.Issuer, c.Audience = client.KeyforgeCards.LoginURL(), client.KeyforgeCards.Audience()
	})

	for name, c := range map[string]*http.Cookie{
		"keyforge.cards token": other,
		"garbage":              {Name: client.MklvTech.SessionCookie(), Value: "x"},
	} {
		page := newSite(nil).send("GET /", c).Body.String()
		has(t, page, signInURL)
		hasNot(t, page, tasksURL)
		_ = name
	}
}

// TestAnExpiredSessionRenews sends the browser to the login host one time.
func TestAnExpiredSessionRenews(t *testing.T) {
	s := newSite(nil)
	old := session(t, func(c *client.Claims) {
		c.IssuedAt -= 3600
		c.Expires -= 3600
	})

	w := s.send("GET /", old)

	want := "https://login.mklv.tech/refresh?return=" + url.QueryEscape("https://mklv.tech/")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != want {
		t.Errorf("the answer is %d to %q", w.Code, w.Header().Get("Location"))
	}

	r := httptest.NewRequest(http.MethodGet, "https://mklv.tech/", nil)
	r.Header.Set("Sec-Fetch-Mode", "navigate")
	r.AddCookie(old)
	r.AddCookie(&http.Cookie{Name: client.MklvTech.RefreshedCookie(), Value: "1"})

	back := httptest.NewRecorder()
	s.handler.ServeHTTP(back, r)

	if back.Code != http.StatusOK {
		t.Errorf("the page after the refresh is %d", back.Code)
	}

	has(t, back.Body.String(), signInURL)
}

func TestTheLegalPages(t *testing.T) {
	s := newSite(nil)

	for path, texts := range map[string][]string{
		"/privacy": {
			"<title>Privacy · mklv.tech</title>", "<h1>Privacy</h1>",
			"<code>mklv_session</code>", "<code>mklv-theme</code>",
			`href="https://login.mklv.tech/account"`,
			"other sites that the same person", "personal tokens", "one-way hash",
			"15 minutes", "30 days",
		},
		"/terms": {
			"<title>Terms of use · mklv.tech</title>", "<h1>Terms of use</h1>",
			"13 and older", `"as is"`,
			"deletes it on the other sites where it works",
		},
	} {
		w := s.send("GET "+path, nil)
		page := w.Body.String()

		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "public, max-age=3600" {
			t.Errorf("%s is %d %q", path, w.Code, w.Header().Get("Cache-Control"))
		}

		has(t, page, append(texts,
			`<link rel="canonical" href="https://mklv.tech`+path+`">`,
			`<a href="mailto:support@mklv.tech">support@mklv.tech</a>`,
			`<a href="/privacy">Privacy</a>`, `<a href="/terms">Terms of use</a>`,
		)...)
		hasNot(t, page, "keyforge.cards", "kf_", "kf-")

		// The text is the same for each reader, so a session changes nothing.
		in := session(t, func(c *client.Claims) { c.Expires -= 3600 })
		if got := s.send("GET "+path, in); got.Code != http.StatusOK || got.Body.String() != page {
			t.Errorf("%s with a session is %d", path, got.Code)
		}
	}
}

func TestAnotherPathIsNotFound(t *testing.T) {
	w := newSite(nil).send("GET /none", nil)
	if w.Code != http.StatusNotFound {
		t.Errorf("the answer is %d", w.Code)
	}

	has(t, w.Body.String(), "Page not found", "noindex")
}

func TestTheStaticFiles(t *testing.T) {
	w := newSite(nil).send("GET /favicon.svg", nil)
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/svg") {
		t.Errorf("the icon is %d %q", w.Code, w.Header().Get("Content-Type"))
	}
}

func TestTheHeaders(t *testing.T) {
	h := newSite(nil).send("GET /", nil).Header()
	for name, want := range map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
		"X-Robots-Tag":            "noai, noimageai",
		"Content-Security-Policy": "default-src 'none'",
	} {
		if got := h.Get(name); !strings.HasPrefix(got, want) {
			t.Errorf("%s is %q", name, got)
		}
	}
}

// TestTheWholeWarmRun goes through the real Warmer, with a fake network.
func TestTheWholeWarmRun(t *testing.T) {
	network := roundTrip(func(r *http.Request) *http.Response {
		w := httptest.NewRecorder()

		switch r.URL.Host {
		case "metadata.google.internal":
			_, _ = w.WriteString(`{"access_token":"t"}`)
		case "run.googleapis.com":
			_, _ = w.WriteString(`{"services":[
				{"name":"projects/p/services/ok","uri":"https://ok.test","labels":{"warm":"true"}},
				{"name":"projects/p/services/bad","uri":"https://bad.test","labels":{"warm":"true"}}]}`)
		case "bad.test":
			w.WriteHeader(http.StatusInternalServerError)
		}

		return w.Result()
	})

	w := newSite(warm.New(warm.Config{
		HTTP:   &http.Client{Transport: network},
		Logger: slog.New(slog.DiscardHandler),
	})).send("POST /api/warm", nil)

	var got struct {
		Timestamp              string
		Total, Success, Failed int
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}

	if w.Code != http.StatusOK || got.Total != 2 || got.Success != 1 || got.Failed != 1 ||
		got.Timestamp == "" {
		t.Errorf("the answer is %d %s", w.Code, w.Body)
	}
}

type roundTrip func(r *http.Request) *http.Response

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
