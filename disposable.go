// Package disposable keeps throwaway email addresses (Mailinator, temp-mail and the like) out of a Laravel Go
// application. List it in laravel.Options.Packages, then add the Indisposable rule to a form.
package disposable

import (
	"context"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/schedule"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

const (
	// DefaultMessage is what a visitor reads when their address is refused.
	DefaultMessage = "Disposable email addresses are not allowed."

	// DefaultSource is the list that updates come from.
	DefaultSource = "https://cdn.jsdelivr.net/gh/disposable/disposable-email-domains@master/domains.json"

	// DefaultMinDomains is well under the default list's usual 110,000 domains.
	DefaultMinDomains = 50_000

	lookupTimeout = 2 * time.Second
)

// Config is the package's settings.
type Config struct {
	// AllowedDomains are accepted even when the list has them, along with their subdomains and every domain whose mail
	// they handle. DISPOSABLE_EMAIL_ALLOWED sets them, separated by commas. The major mail providers are always allowed.
	AllowedDomains []string
	// InspectMX also refuses a domain whose mail servers are on the list, which catches new domains in front of known
	// services. It costs a DNS lookup for each address. DISPOSABLE_EMAIL_MX sets it, and it is on unless set.
	InspectMX bool
	// IncludeSubdomains also refuses subdomains of listed domains. DISPOSABLE_EMAIL_SUBDOMAINS sets it, and it is on
	// unless set.
	IncludeSubdomains bool
	// Message is what the Indisposable rule answers. DISPOSABLE_EMAIL_MESSAGE sets it.
	Message string
	// AutoUpdate schedules disposable-email:update every day. DISPOSABLE_EMAIL_AUTO_UPDATE sets it, and it is on unless
	// set.
	AutoUpdate bool
	// Source is a URL that answers with a JSON array of domains. DISPOSABLE_EMAIL_SOURCE sets it.
	Source string
	// MinDomains is the fewest domains a download may have. A shorter one is taken for a fault and the list in use is
	// kept. Lower it for a small Source of your own.
	MinDomains int
	// Path is where the updated list is saved. It is storage/framework/disposable-email-domains.txt unless set.
	Path string
	// LookupMX finds a domain's mail servers. It is net.DefaultResolver.LookupMX unless set; tests may replace it.
	LookupMX func(ctx context.Context, domain string) ([]*net.MX, error)
}

// Domains knows the disposable email domains. Install it with laravel.Options.Packages.
type Domains struct {
	configure []func(cfg *Config)
	cfg       Config
	allowed   map[string]bool

	mu       sync.Mutex
	modified time.Time
	updated  map[string]bool
}

// New returns the package. Each configure function changes the settings that the package read from the environment.
func New(configure ...func(cfg *Config)) *Domains {
	return &Domains{configure: configure}
}

// Register installs the package in an application.
func (d *Domains) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := Config{
		AllowedDomains:    strings.Split(env.String("DISPOSABLE_EMAIL_ALLOWED", ""), ","),
		InspectMX:         env.Bool("DISPOSABLE_EMAIL_MX", true),
		IncludeSubdomains: env.Bool("DISPOSABLE_EMAIL_SUBDOMAINS", true),
		Message:           env.String("DISPOSABLE_EMAIL_MESSAGE", DefaultMessage),
		AutoUpdate:        env.Bool("DISPOSABLE_EMAIL_AUTO_UPDATE", true),
		Source:            env.String("DISPOSABLE_EMAIL_SOURCE", DefaultSource),
		MinDomains:        DefaultMinDomains,
		Path:              app.Config().App.StoragePath("framework", "disposable-email-domains.txt"),
		LookupMX:          net.DefaultResolver.LookupMX,
	}
	for _, change := range d.configure {
		change(&cfg)
	}

	d.cfg = cfg
	d.allowed = make(map[string]bool, len(trusted)+len(cfg.AllowedDomains))
	for _, name := range slices.Concat(trusted, cfg.AllowedDomains) {
		if name = normalize(name); name != "" {
			d.allowed[name] = true
		}
	}

	app.Services(d)
	app.Commands(&Update{domains: d})
	if cfg.AutoUpdate {
		app.Schedule(func(_ context.Context, s *schedule.Schedule) {
			s.Command("disposable-email:update").DailyAt("03:20")
		})
	}

	return nil
}

// From returns the Domains that ctx's application installed.
func From(ctx context.Context) *Domains {
	return laravel.ServicesOf[*Domains](ctx)
}

// Message is the configured refusal, for places that refuse an address without the Indisposable rule.
func (d *Domains) Message() string {
	return d.cfg.Message
}

// IsDisposable is whether the address belongs to a disposable email service. Anything that isn't an email address is
// not, so pair it with a check of the address itself. When a mail server lookup fails, the answer is also no.
func (d *Domains) IsDisposable(ctx context.Context, email string) bool {
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return false
	}

	domain := normalize(email[at+1:])
	if domain == "" || d.isAllowed(domain) {
		return false
	}

	list := d.list(ctx)
	if list[domain] || d.cfg.IncludeSubdomains && onList(list, domain) {
		return true
	}
	if !d.cfg.InspectMX {
		return false
	}

	lookup, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()

	// The trailing dot keeps the server's own DNS search domains out of it.
	servers, err := d.cfg.LookupMX(lookup, domain+".")
	if err != nil {
		return false
	}

	return slices.ContainsFunc(servers, func(server *net.MX) bool {
		host := normalize(server.Host)

		return !d.isAllowed(host) && onList(list, host)
	})
}

func (d *Domains) isAllowed(host string) bool {
	return slices.ContainsFunc(family(host), func(name string) bool { return d.allowed[name] })
}

// list returns the updated list, or the bundled one before the first update. The scheduler is often another process, so
// a newer file replaces the list in memory.
func (d *Domains) list(ctx context.Context) map[string]bool {
	info, err := os.Stat(d.cfg.Path)
	if err != nil {
		return bundled()
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if d.updated != nil && d.modified.Equal(info.ModTime()) {
		return d.updated
	}

	content, err := os.ReadFile(d.cfg.Path)
	if err != nil {
		slog.WarnContext(ctx, "The updated disposable email list could not be read, so the bundled one is used.", "error", err)

		return bundled()
	}

	d.updated, d.modified = parse(string(content)), info.ModTime()

	return d.updated
}

// onList is whether the host, or a domain it sits under, is on the list.
func onList(list map[string]bool, host string) bool {
	return slices.ContainsFunc(family(host), func(name string) bool { return list[name] })
}

// family is the host and the domains above it, down to the one somebody registered. It stops there because the list
// holds shared endings such as za.com, and the owners of the domains under those have nothing to do with each other.
func family(host string) []string {
	names := []string{host}

	registered, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return names
	}

	for host != registered {
		_, host, _ = strings.Cut(host, ".")
		names = append(names, host)
	}

	return names
}

// normalize lowercases a domain and turns an international one into the punycode the list uses.
func normalize(domain string) string {
	domain = strings.ToLower(strings.Trim(strings.TrimSpace(domain), "."))
	if ascii, err := idna.Lookup.ToASCII(domain); err == nil {
		return ascii
	}

	return domain
}
