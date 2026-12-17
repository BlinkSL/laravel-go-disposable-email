# Laravel Go Disposable Email

Keeps throwaway email addresses (Mailinator, temp-mail, YOPmail and about 110,000 more domains) out of your [Laravel Go](https://go.laravel.com) application. It is a port of [Propaganistas/Laravel-Disposable-Email](https://github.com/Propaganistas/Laravel-Disposable-Email) for PHP and uses the same list, [disposable/disposable-email-domains](https://github.com/disposable/disposable-email-domains).

## Installation

Requires Go 1.27 and Laravel Go 0.3.

```shell
go get github.com/PoeStudiosOfficial/laravel-go-disposable-email
```

List the package in `bootstrap/app.go`:

```go
import disposable "github.com/PoeStudiosOfficial/laravel-go-disposable-email"

func Options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{disposable.New()},
		// ...
	}
}
```

## Usage

Add the rule to a form, after `rule.Email`:

```go
func (f *Signup) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email, disposable.Indisposable),
	)
}
```

Give one field its own message with `rule.Message(disposable.Indisposable, "Use your work email.")`.

Anywhere else, such as after a social sign-in, ask directly:

```go
domains := disposable.From(r)
if domains.IsDisposable(r, email) {
	return web.Invalid("email", domains.Message())
}
```

## How an address is checked

1. **The list.** The domain, or a domain it is under, is on the list. Shared endings that are listed, such as `za.com`, don't block the separate businesses registered under them.
2. **The mail servers.** The domain's MX records point at a listed service. Disposable services keep adding new domains in front of the same mail servers, so this catches many that aren't listed yet. It is a DNS lookup of at most 2 seconds, and if it fails the address is accepted.

Some real mail services are on the list too, such as ImprovMX and Yandex's mail servers. The package always allows those and the major providers, so businesses that use them aren't refused.

## Keeping the list up to date

The package comes with a list and schedules `disposable-email:update` daily at 03:20. Run your application's scheduler (`schedule:work`) and there is nothing else to do. You may also run it yourself:

```shell
go run . disposable-email:update
```

The new list is saved in `storage/framework` and picked up without a restart. If the scheduler runs on another machine or container, share the storage directory with your web servers. A download that fails or is far too short is ignored.

## Configuration

| Variable | Default | What it does |
| --- | --- | --- |
| `DISPOSABLE_EMAIL_ALLOWED` | | Domains to accept although they are listed, separated by commas. Also allows domains whose mail they handle |
| `DISPOSABLE_EMAIL_MX` | `true` | Check the domain's mail servers |
| `DISPOSABLE_EMAIL_SUBDOMAINS` | `true` | Refuse subdomains of listed domains |
| `DISPOSABLE_EMAIL_MESSAGE` | `Disposable email addresses are not allowed.` | The rule's message |
| `DISPOSABLE_EMAIL_AUTO_UPDATE` | `true` | Schedule the daily update |
| `DISPOSABLE_EMAIL_SOURCE` | The list above, from jsDelivr | A URL that answers with a JSON array of domains |

Or change the settings in code:

```go
disposable.New(func(cfg *disposable.Config) {
	cfg.AllowedDomains = append(cfg.AllowedDomains, "example.com")
	cfg.MinDomains = 100 // for a small Source of your own
})
```

## Testing your application

Replace the DNS lookup so that your tests don't use the network:

```go
cfg.LookupMX = func(context.Context, string) ([]*net.MX, error) { return nil, nil }
```

Or set `DISPOSABLE_EMAIL_MX=false` in your tests' environment.

## Differences from the PHP package

- The mail server check and subdomain matching are on by default.
- Real mail services on the list are allowed, and shared endings don't match the domains under them.
- The daily update is scheduled for you.

## License

MIT. See [LICENSE](LICENSE) and [NOTICE.md](NOTICE.md).
