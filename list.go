package disposable

import (
	_ "embed"
	"strings"
	"sync"
)

// trusted are real mail services that are on the default list, or that would lock out many people if they ever were. A
// business on its own domain is matched by its mail server, so one wrong host here refuses everyone who uses it.
var trusted = []string{
	"aol.com", "cafe24.com", "emailowl.com", "forwardemail.net", "gmail.com", "gmx.com", "gmx.net", "google.com",
	"googlemail.com", "hotmail.com", "icloud.com", "improvmx.com", "live.com", "mail.com", "mail.ru", "me.com", "msn.com",
	"namecheap.com", "outlook.com", "proton.me", "protonmail.ch", "protonmail.com", "qq.com", "secureserver.net",
	"yahoo.com", "yahoodns.net", "yandex.com", "yandex.net", "yandex.ru", "ymail.com", "zoho.com", "zoho.eu",
}

//go:embed domains.txt
var bundledText string

// bundled is the list the package was released with.
var bundled = sync.OnceValue(func() map[string]bool { return parse(bundledText) })

// parse reads a list with one domain on each line.
func parse(text string) map[string]bool {
	domains := make(map[string]bool, strings.Count(text, "\n"))
	for line := range strings.Lines(text) {
		if name := strings.TrimSpace(line); name != "" {
			domains[name] = true
		}
	}

	return domains
}
