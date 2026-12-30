// Package sdk is sim-go's embeddable facade.
//
// This is the product: console's server-go imports this package, and the
// `sim-go` CLI is a thin consumer of it. Drivers live behind the Driver
// interface; callers dispatch by platform string ("ios"|"android") and never
// touch simctl/adb directly.
package sdk

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/Adelodunpeter25/sim-go/internal/android"
	"github.com/Adelodunpeter25/sim-go/internal/driver"
	"github.com/Adelodunpeter25/sim-go/internal/idb"
	"github.com/Adelodunpeter25/sim-go/internal/ios"
)

// Device is one emulator/simulator, normalized across platforms.
type Device = driver.Device

// Driver talks to one platform's toolchain.
type Driver = driver.Driver

// Client owns one driver per platform.
type Client struct {
	drivers map[string]Driver
	hub     *streamHub
}

// New builds a Client with the built-in drivers.
func New() *Client {
	c := &Client{drivers: map[string]Driver{
		"ios":     ios.Driver{},
		"android": android.Driver{},
	}}
	c.hub = newStreamHub(c.ListAll)
	c.hub.find = c.findBooted
	return c
}

// Close tears down pooled helper processes (idb companions). One-shot
// callers must defer it: macOS has no parent-death signal, so an unclosed
// companion would outlive the process.
func (c *Client) Close() error {
	c.hub.closeAll()
	idb.CloseAll()
	return nil
}

// Driver resolves a platform name or returns a descriptive error.
func (c *Client) Driver(platform string) (Driver, error) {
	d, ok := c.drivers[platform]
	if !ok {
		return nil, fmt.Errorf("unknown platform %q (want ios|android)", platform)
	}
	return d, nil
}

// ListAll returns every device on every platform, sorted for stable output.
func (c *Client) ListAll(ctx context.Context) ([]Device, error) {
	var all []Device
	var errs []error
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, d := range c.drivers {
		wg.Add(1)
		go func(d Driver) {
			defer wg.Done()
			devs, err := d.List(ctx)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", d.Name(), err))
				return
			}
			all = append(all, devs...)
		}(d)
	}
	wg.Wait()
	sort.Slice(all, func(i, j int) bool {
		if all[i].Platform != all[j].Platform {
			return all[i].Platform < all[j].Platform
		}
		return all[i].Name < all[j].Name
	})
	if len(all) == 0 && len(errs) > 0 {
		return nil, errs[0]
	}
	return all, nil
}

// ErrPackageDisabled reports that an Android package is disabled (typically
// by Slim's fixed profile). Hosts match with errors.Is and should offer
// Restore (or a reboot without slim) instead of surfacing a raw adb/monkey dump.
var ErrPackageDisabled = errors.New("package disabled")

// bootedFinder is implemented by drivers that can find a running device
// faster than by listing every device they know.
type bootedFinder interface {
	FindBooted(ctx context.Context, id string) (Device, bool, error)
}

func (c *Client) findBooted(ctx context.Context, platform, id string) (Device, bool, error) {
	d, err := c.Driver(platform)
	if err != nil {
		return Device{}, false, err
	}
	return findBooted(ctx, d, id)
}

// findBooted returns the running device with this ID, else with this name.
func findBooted(ctx context.Context, d Driver, id string) (Device, bool, error) {
	if f, ok := d.(bootedFinder); ok {
		return f.FindBooted(ctx, id)
	}
	devs, err := d.List(ctx)
	if err != nil {
		return Device{}, false, err
	}
	for _, byName := range []bool{false, true} {
		for _, dev := range devs {
			matched := dev.ID == id
			if byName {
				matched = dev.Name == id
			}
			if matched && (dev.State == "Booted" || dev.State == "device") {
				return dev, true, nil
			}
		}
	}
	return Device{}, false, nil
}

// ResolveID maps any accepted device identifier — serial/UDID or AVD/simulator
// name — to the canonical live ID the drivers' verbs expect (Android:
// emulator-XXXX serial; iOS: UDID). Exact ID wins over name; only booted
// devices resolve. Unknown or shutdown devices error. This is the single
// identity rule SDK Session/Launch/Slim/Restore use, so booting by AVD name
// ("Pixel_5_API_35") and then acting by that same name works without first
// learning the emulator-XXXX serial.
func (c *Client) ResolveID(ctx context.Context, platform, id string) (string, error) {
	d, err := c.Driver(platform)
	if err != nil {
		return "", err
	}
	if dev, ok, err := findBooted(ctx, d, id); err != nil {
		return "", err
	} else if ok {
		return dev.ID, nil
	}
	if died := android.ExitError(id); platform == "android" && died != nil {
		return "", fmt.Errorf("no booted %s device %q: %w", platform, id, died)
	}
	return "", fmt.Errorf("no booted %s device %q", platform, id)
}

// IsBooted resolves the device exactly (never aliases) and reports boot state.
func (c *Client) IsBooted(ctx context.Context, platform, id string) (bool, error) {
	d, err := c.Driver(platform)
	if err != nil {
		return false, err
	}
	// The full list is only needed to tell a shutdown device from an unknown one.
	if f, ok := d.(bootedFinder); ok {
		if _, booted, err := f.FindBooted(ctx, id); err == nil && booted {
			return true, nil
		}
	}
	devs, err := d.List(ctx)
	if err != nil {
		return false, err
	}
	for _, dev := range devs {
		if dev.ID == id || dev.Name == id {
			switch dev.State {
			case "Booted", "device":
				return true, nil
			default:
				return false, nil
			}
		}
	}
	return false, fmt.Errorf("no %s device %q", platform, id)
}

// Thin pass-throughs so callers live in sdk and never import drivers.

func (c *Client) Boot(ctx context.Context, platform, id string) error {
	return c.boot(ctx, platform, id, nil)
}

// boot routes Env to BootEnv when overrides are present, else Boot.
func (c *Client) boot(ctx context.Context, platform, id string, env map[string]string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	if len(env) > 0 {
		return d.BootEnv(ctx, id, env)
	}
	return d.Boot(ctx, id)
}

// BootOptions tunes BootWith. The zero value behaves exactly like Boot.
type BootOptions struct {
	// Slim applies the fixed slim profile once the device has finished
	// booting. If slim fails the device is left running and the error is
	// returned wrapped, so callers can tell boot succeeded.
	Slim bool
	// Env holds per-boot environment overrides applied on top of the
	// process environment for this boot only (e.g. SIM_GO_ANDROID_GPU).
	// Filtering is the caller's job; empty means Boot behaves as before.
	Env map[string]string
}

// BootWith boots a device (blocking until it is ready, as Boot does) and then
// applies opts. Android accepts an AVD name or serial; the live serial is
// resolved after boot because slim needs it.
func (c *Client) BootWith(ctx context.Context, platform, id string, opts BootOptions) error {
	if err := c.boot(ctx, platform, id, opts.Env); err != nil {
		return err
	}
	if !opts.Slim {
		return nil
	}
	target, err := c.bootedID(ctx, platform, id)
	if err != nil {
		return fmt.Errorf("booted, but slim failed: %w", err)
	}
	if err := c.Slim(ctx, platform, target); err != nil {
		return fmt.Errorf("booted, but slim failed: %w", err)
	}
	return nil
}

// bootedID maps a user-supplied id (UDID, serial, or AVD/device name) to the
// ID of the live booted device the drivers' verbs expect.
func (c *Client) bootedID(ctx context.Context, platform, id string) (string, error) {
	return c.ResolveID(ctx, platform, id)
}

// canonicalID resolves id to its live canonical ID when booted; if resolution
// fails (unknown/shutdown device) it returns id unchanged so the driver
// produces its own precise error. Used by pass-through verbs whose drivers
// need a serial (adb -s) but whose callers may pass an AVD name.
func (c *Client) canonicalID(ctx context.Context, platform, id string) string {
	if resolved, err := c.ResolveID(ctx, platform, id); err == nil {
		return resolved
	}
	return id
}

func (c *Client) Shutdown(ctx context.Context, platform, id string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.Shutdown(ctx, id)
}

func (c *Client) Slim(ctx context.Context, platform, id string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.Slim(ctx, c.canonicalID(ctx, platform, id))
}

func (c *Client) Restore(ctx context.Context, platform, id string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.Restore(ctx, c.canonicalID(ctx, platform, id))
}

func (c *Client) Launch(ctx context.Context, platform, id, app string) (string, error) {
	d, err := c.Driver(platform)
	if err != nil {
		return "", err
	}
	out, err := d.Launch(ctx, c.canonicalID(ctx, platform, id), app)
	if err != nil && errors.Is(err, android.ErrPackageDisabled) {
		return "", fmt.Errorf("%w: %s (slim-disabled; call Restore or reboot without slim)", ErrPackageDisabled, app)
	}
	return out, err
}

func (c *Client) Terminate(ctx context.Context, platform, id, app string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.Terminate(ctx, id, app)
}

func (c *Client) Install(ctx context.Context, platform, id, appPath string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.Install(ctx, id, appPath)
}

func (c *Client) Uninstall(ctx context.Context, platform, id, app string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.Uninstall(ctx, id, app)
}

func (c *Client) IsInstalled(ctx context.Context, platform, id, app string) (bool, error) {
	d, err := c.Driver(platform)
	if err != nil {
		return false, err
	}
	return d.IsInstalled(ctx, id, app)
}

func (c *Client) Press(ctx context.Context, platform, id, button string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.Press(ctx, id, button)
}

func (c *Client) SetAppearance(ctx context.Context, platform, id, mode string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.SetAppearance(ctx, id, mode)
}

// Appearance returns the device's current UI mode.
func (c *Client) Appearance(ctx context.Context, platform, id string) (string, error) {
	d, err := c.Driver(platform)
	if err != nil {
		return "", err
	}
	return d.Appearance(ctx, id)
}

func (c *Client) Tap(ctx context.Context, platform, id string, x, y int) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.Tap(ctx, id, x, y)
}

func (c *Client) Swipe(ctx context.Context, platform, id string, x1, y1, x2, y2, ms int) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.Swipe(ctx, id, x1, y1, x2, y2, ms)
}

func (c *Client) Type(ctx context.Context, platform, id, text string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.Type(ctx, id, text)
}

func (c *Client) ClearText(ctx context.Context, platform, id string, length int) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.ClearText(ctx, id, length)
}

func (c *Client) Key(ctx context.Context, platform, id, code string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.Key(ctx, id, code)
}

func (c *Client) OpenURL(ctx context.Context, platform, id, url string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	err = d.OpenURL(ctx, c.canonicalID(ctx, platform, id), url)
	if err != nil && errors.Is(err, android.ErrPackageDisabled) {
		return fmt.Errorf("%w: handling %s (browser/package slim-disabled; call Restore or reboot without slim): %w", ErrPackageDisabled, url, err)
	}
	return err
}

func (c *Client) Screenshot(ctx context.Context, platform, id, outPath string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	return d.Screenshot(ctx, id, outPath)
}
