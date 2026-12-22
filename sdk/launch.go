package sdk

import (
	"context"
	"errors"
	"fmt"

	"github.com/Adelodunpeter25/sim-go/internal/android"
	"github.com/Adelodunpeter25/sim-go/internal/driver"
)

type (
	LaunchOptions = driver.LaunchOptions
	LogOptions    = driver.LogOptions
)

// LaunchWith launches app with extras and, if opts.Fresh, wipes its data first.
func (c *Client) LaunchWith(ctx context.Context, platform, id, app string, opts LaunchOptions) (string, error) {
	d, err := c.Driver(platform)
	if err != nil {
		return "", err
	}
	out, err := d.LaunchWith(ctx, c.canonicalID(ctx, platform, id), app, opts)
	if errors.Is(err, android.ErrPackageDisabled) {
		return "", fmt.Errorf("%w: %s (slim-disabled; call Restore or reboot without slim)", ErrPackageDisabled, app)
	}
	return out, err
}

// Logs returns recent device log lines, optionally for one app or crashes only.
func (c *Client) Logs(ctx context.Context, platform, id string, opts LogOptions) (string, error) {
	d, err := c.Driver(platform)
	if err != nil {
		return "", err
	}
	return d.Logs(ctx, c.canonicalID(ctx, platform, id), opts)
}
