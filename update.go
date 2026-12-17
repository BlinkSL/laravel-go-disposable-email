package disposable

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.laravel.com/console"
	"go.laravel.com/httpclient"
)

var hostname = regexp.MustCompile(`^[a-z0-9_-]+(\.[a-z0-9_-]+)+$`)

// Update is the disposable-email:update command, which downloads the newest list.
type Update struct {
	domains *Domains
}

// Name is what the command is run as.
func (*Update) Name() string { return "disposable-email:update" }

// Description is shown in the list of commands.
func (*Update) Description() string { return "Download the newest list of disposable email domains" }

// Run downloads the list and says how many domains it has.
func (u *Update) Run(ctx context.Context, c *console.Console) error {
	count, err := u.domains.Update(ctx)
	if err != nil {
		return err
	}

	c.Infof("Saved %d disposable email domains.", count)

	return nil
}

// Update downloads the newest list for every process that shares the storage directory, and returns how many domains
// it has. On an error the list in use is kept.
func (d *Domains) Update(ctx context.Context) (int, error) {
	res, err := httpclient.Timeout(time.Minute).Get(ctx, d.cfg.Source)
	if err != nil {
		return 0, err
	}
	if err := res.EnsureSuccessful(); err != nil {
		return 0, err
	}

	names, err := res.JSON[[]string]()
	if err != nil {
		return 0, fmt.Errorf("the disposable email list is not a JSON array of domains: %w", err)
	}

	kept := make([]string, 0, len(names))
	for _, name := range names {
		if name = normalize(name); hostname.MatchString(name) {
			kept = append(kept, name)
		}
	}
	slices.Sort(kept)
	kept = slices.Compact(kept)

	if len(kept) < d.cfg.MinDomains {
		return 0, fmt.Errorf("the downloaded list has %d domains and at least %d were expected, so the old one was kept", len(kept), d.cfg.MinDomains)
	}

	return len(kept), save(d.cfg.Path, strings.Join(kept, "\n")+"\n")
}

// save swaps the file in whole, so nothing ever reads half a list.
func save(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	file, err := os.CreateTemp(filepath.Dir(path), "disposable-email-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())

	_, err = file.WriteString(content)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}

	return os.Rename(file.Name(), path)
}
