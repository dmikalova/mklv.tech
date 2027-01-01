package warm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const (
	tokenAt = "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token"
	listAt  = "https://run.googleapis.com/v2/projects/mklv-infrastructure/locations/us-west1/services"
)

// answers is a fake network: it gives an answer for each URL.
type answers func(r *http.Request) (*http.Response, error)

func (f answers) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answer(status int, body string) (*http.Response, error) {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func newTest(f answers) *Warmer {
	return New(Config{HTTP: &http.Client{Transport: f}, Logger: slog.New(slog.DiscardHandler)})
}

// cloud answers the token and the list of the services, and gives each other
// request to health.
func cloud(list string, health answers) answers {
	return func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case tokenAt:
			if r.Header.Get("Metadata-Flavor") != "Google" {
				return answer(http.StatusForbidden, "no flavor")
			}

			return answer(http.StatusOK, `{"access_token":"t"}`)
		case listAt:
			if r.Header.Get("Authorization") != "Bearer t" {
				return answer(http.StatusUnauthorized, "no token")
			}

			return answer(http.StatusOK, list)
		default:
			return health(r)
		}
	}
}

func TestWarmFailsWithoutAToken(t *testing.T) {
	w := newTest(func(*http.Request) (*http.Response, error) {
		return answer(http.StatusInternalServerError, "no")
	})

	_, err := w.Warm(t.Context())
	if err == nil || !strings.Contains(err.Error(), "failed to get access token: 500") {
		t.Errorf("the error is %v", err)
	}
}

func TestWarmFailsWithoutTheList(t *testing.T) {
	w := newTest(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == tokenAt {
			return answer(http.StatusOK, `{"access_token":"t"}`)
		}

		return answer(http.StatusForbidden, "denied")
	})

	_, err := w.Warm(t.Context())
	if err == nil || !strings.Contains(err.Error(), "Cloud Run API error 403: denied") {
		t.Errorf("the error is %v", err)
	}
}

// TestWarmWithoutServices needs a list, not nil: the JSON of the answer is [].
func TestWarmWithoutServices(t *testing.T) {
	got, err := newTest(cloud(`{}`, nil)).Warm(t.Context())
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("the results are %#v, %v", got, err)
	}
}

func TestWarmOnlyTheLabel(t *testing.T) {
	const list = `{"services":[
		{"name":"projects/p/services/ok","uri":"https://ok.test","labels":{"warm":"true"}},
		{"name":"projects/p/services/bad","uri":"https://bad.test","labels":{"warm":"true"}},
		{"name":"projects/p/services/refused","uri":"https://refused.test","labels":{"warm":"true"}},
		{"name":"projects/p/services/cold","uri":"https://cold.test","labels":{"warm":"false"}},
		{"name":"projects/p/services/unlabeled","uri":"https://unlabeled.test"}
	]}`

	w := newTest(cloud(list, func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "" {
			t.Errorf("the request is %s with %v", r.Method, r.Header)
		}

		switch r.URL.String() {
		case "https://ok.test/health":
			return answer(http.StatusNoContent, "")
		case "https://bad.test/health":
			return answer(http.StatusServiceUnavailable, "down")
		case "https://refused.test/health":
			return nil, errors.New("refused")
		default:
			t.Errorf("a request goes to %s", r.URL)

			return nil, errors.New("not labeled")
		}
	}))

	got, err := w.Warm(t.Context())
	if err != nil || len(got) != 3 {
		t.Fatalf("the results are %+v, %v", got, err)
	}

	ok, bad, refused := got[0], got[1], got[2]
	if ok.Service != "ok" || ok.Status != OK || ok.URL != "https://ok.test/health" ||
		ok.LatencyMs == nil || ok.Error != "" {
		t.Errorf("ok is %+v", ok)
	}

	if bad.Status != Failed || bad.Error != "HTTP 503" || bad.LatencyMs != nil {
		t.Errorf("bad is %+v", bad)
	}

	if refused.Status != Failed || refused.Error != "refused" || refused.LatencyMs == nil {
		t.Errorf("refused is %+v", refused)
	}
}

// TestTheTimeout gives each service 5 seconds, all at the same time. A slow
// service does not hold the others back.
func TestTheTimeout(t *testing.T) {
	const list = `{"services":[
		{"name":"a","uri":"https://a.test","labels":{"warm":"true"}},
		{"name":"b","uri":"https://b.test","labels":{"warm":"true"}},
		{"name":"c","uri":"https://c.test","labels":{"warm":"true"}}
	]}`

	synctest.Test(t, func(t *testing.T) {
		w := newTest(cloud(list, func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "c.test" {
				time.Sleep(4900 * time.Millisecond)

				return answer(http.StatusOK, "OK")
			}

			<-r.Context().Done()

			return nil, r.Context().Err()
		}))

		start := time.Now()

		got, err := w.Warm(t.Context())
		if err != nil || len(got) != 3 {
			t.Fatalf("the results are %+v, %v", got, err)
		}

		if took := time.Since(start); took != 5*time.Second {
			t.Errorf("the run took %s", took)
		}

		for _, r := range got[:2] {
			if r.Status != Failed || r.Error != "The signal has been aborted" ||
				*r.LatencyMs != 5000 {
				t.Errorf("%s is %+v", r.Service, r)
			}
		}

		if got[2].Status != OK {
			t.Errorf("c is %+v", got[2])
		}
	})
}

// TestTheDiscoveryHasNoTimeout keeps the old behavior: only Cloud Run ends a
// slow discovery.
func TestTheDiscoveryHasNoTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		quick := cloud(`{}`, nil)
		w := newTest(func(r *http.Request) (*http.Response, error) {
			select {
			case <-time.After(time.Minute):
				return quick(r)
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		})

		if _, err := w.Warm(t.Context()); err != nil {
			t.Error(err)
		}
	})
}

// TestTheSettings reads the two variables of the old service, and an empty
// value gives the default.
func TestTheSettings(t *testing.T) {
	for want, c := range map[string]Config{
		listAt: {},
		"https://run.googleapis.com/v2/projects/p/locations/r/services": {Project: "p", Region: "r"},
	} {
		var urls []string

		c.Logger = slog.New(slog.DiscardHandler)
		c.HTTP = &http.Client{Transport: answers(func(r *http.Request) (*http.Response, error) {
			urls = append(urls, r.URL.String())

			return answer(http.StatusOK, `{"access_token":"t"}`)
		})}

		if _, err := New(c).Warm(context.Background()); err != nil {
			t.Fatal(err)
		}

		if !slices.Contains(urls, want) {
			t.Errorf("the requests go to %q, want %s", urls, want)
		}
	}
}

// TestTheJSON pins the fields and their order: people read them in the log.
func TestTheJSON(t *testing.T) {
	ms := int64(0)

	b, err := json.Marshal([]Result{
		{Service: "a", URL: "u", Status: OK, LatencyMs: &ms},
		{Service: "b", URL: "u", Status: Failed, Error: "HTTP 500"},
	})
	if err != nil {
		t.Fatal(err)
	}

	const want = `[{"service":"a","url":"u","status":"ok","latencyMs":0},` +
		`{"service":"b","url":"u","status":"error","error":"HTTP 500"}]`
	if string(b) != want {
		t.Errorf("the JSON is %s", b)
	}
}
