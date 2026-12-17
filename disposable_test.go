package disposable_test

import (
	"context"
	"net"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	disposable "github.com/PoeStudiosOfficial/laravel-go-disposable-email"
)

// mailServers are the only domains with mail servers in these tests, which never ask the network.
var mailServers = map[string]string{
	"fresh-front.com":  "in.mail.tm.",
	"forwarded.com":    "mx1.improvmx.com.",
	"own-mail.com":     "mail.own-mail.com.",
	"partner-mail.com": "mx.mailinator.com.",
}

type signup struct {
	Email string `json:"email"`
}

func (f *signup) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Email, rule.Required, rule.Email, disposable.Indisposable))
}

func newApp(t testing.TB, env map[string]string, configure ...func(cfg *disposable.Config)) *laraveltest.Client {
	t.Helper()

	vars := map[string]string{"APP_BASE_PATH": t.TempDir()}
	for name, value := range env {
		vars[name] = value
	}

	configure = append([]func(cfg *disposable.Config){func(cfg *disposable.Config) {
		cfg.LookupMX = func(_ context.Context, domain string) ([]*net.MX, error) {
			if host, ok := mailServers[strings.TrimSuffix(domain, ".")]; ok {
				return []*net.MX{{Host: host}}, nil
			}

			return nil, &net.DNSError{Err: "no such host", Name: domain, IsNotFound: true}
		}
	}}, configure...)

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{disposable.New(configure...)},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Post("/signup", func(r *web.Request) *web.Response {
					if _, err := r.Validate[signup](); err != nil {
						return web.Fail(err)
					}

					return web.Text("welcome")
				})
			},
		},
	}, laraveltest.Env(vars))
}

func check(t *testing.T, client *laraveltest.Client, email string, want bool) {
	t.Helper()

	if got := disposable.From(client.Context()).IsDisposable(client.Context(), email); got != want {
		t.Errorf("IsDisposable(%q) = %t, want %t", email, got, want)
	}
}

func TestItKnowsDisposableAddresses(t *testing.T) {
	client := newApp(t, nil)

	for email, want := range map[string]bool{
		"a@mailinator.com":     true,
		"a@YOPmail.com":        true,
		"a@box.mailinator.com": true,
		"a@fresh-front.com":    true, // not listed, but its mail server is
		"a@gmail.com":          false,
		"a@own-mail.com":       false,
		"a@no-dns-answer.com":  false,
		"a@forwarded.com":      false, // improvmx.com is listed, but is a real forwarding service
		"a@acme.za.com":        false, // za.com is listed, but is a shared ending
		"a@bücher.example":     false,
		"mailinator.com":       false,
		"a@":                   false,
		"":                     false,
	} {
		check(t, client, email, want)
	}
}

func TestTheRuleRefusesDisposableAddresses(t *testing.T) {
	client := newApp(t, nil)

	client.PostJSON("/api/signup", map[string]any{"email": "a@mailinator.com"}).AssertStatus(422).AssertSee(disposable.DefaultMessage)
	client.PostJSON("/api/signup", map[string]any{"email": "a@gmail.com"}).AssertOK().AssertSee("welcome")
}

func TestTheMessageCanBeChanged(t *testing.T) {
	client := newApp(t, map[string]string{"DISPOSABLE_EMAIL_MESSAGE": "Use your real email."})

	client.PostJSON("/api/signup", map[string]any{"email": "a@mailinator.com"}).AssertStatus(422).AssertSee("Use your real email.")
}

func TestDomainsCanBeAllowed(t *testing.T) {
	for name, client := range map[string]*laraveltest.Client{
		"environment": newApp(t, map[string]string{"DISPOSABLE_EMAIL_ALLOWED": "example.org, Mailinator.com"}),
		"code": newApp(t, nil, func(cfg *disposable.Config) {
			cfg.AllowedDomains = append(cfg.AllowedDomains, "mailinator.com")
		}),
	} {
		t.Run(name, func(t *testing.T) {
			check(t, client, "a@mailinator.com", false)
			check(t, client, "a@partner-mail.com", false)
			check(t, client, "a@yopmail.com", true)
		})
	}
}

func TestMXInspectionCanBeTurnedOff(t *testing.T) {
	client := newApp(t, map[string]string{"DISPOSABLE_EMAIL_MX": "false"}, func(cfg *disposable.Config) {
		cfg.LookupMX = func(context.Context, string) ([]*net.MX, error) {
			t.Error("the network was asked")

			return nil, nil
		}
	})

	check(t, client, "a@fresh-front.com", false)
	check(t, client, "a@mailinator.com", true)
}

func TestSubdomainsCanBeLeftAlone(t *testing.T) {
	client := newApp(t, map[string]string{"DISPOSABLE_EMAIL_SUBDOMAINS": "false"})

	check(t, client, "a@box.mailinator.com", false)
	check(t, client, "a@mailinator.com", true)
	check(t, client, "a@fresh-front.com", true)
}

func TestTheListCanBeUpdated(t *testing.T) {
	client := newApp(t, nil, func(cfg *disposable.Config) { cfg.MinDomains = 2 })
	list := []string{"brand-new-temp.com"}
	httpclienttest.New(client).Respond("cdn.jsdelivr.net/*", httpclienttest.AnswerFunc(func(*httpclienttest.Request) httpclienttest.Answer {
		return httpclienttest.JSON(list)
	}))

	// A download that is too short is a fault at the other end, so the list in use stays.
	client.Command("disposable-email:update").AssertFailed()
	check(t, client, "a@brand-new-temp.com", false)
	check(t, client, "a@mailinator.com", true)

	list = append(list, "Another-Temp.com", "not a domain")
	client.Command("disposable-email:update").AssertSuccessful().AssertErrorOutputContains("Saved 2 disposable email domains.")
	check(t, client, "a@brand-new-temp.com", true)
	check(t, client, "a@another-temp.com", true)
}

func TestTheUpdateIsScheduledUnlessTurnedOff(t *testing.T) {
	newApp(t, nil).Command("schedule:list").AssertSuccessful().AssertOutputContains("disposable-email:update")
	newApp(t, map[string]string{"DISPOSABLE_EMAIL_AUTO_UPDATE": "false"}).Command("schedule:list").AssertOutputMissing("disposable-email:update")
}
