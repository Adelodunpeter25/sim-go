package sdk

import (
	"context"
	"fmt"

	"github.com/Adelodunpeter25/sim-go/internal/android"
	"github.com/Adelodunpeter25/sim-go/internal/idb"
)

// InstalledApp describes one installed application.
type InstalledApp struct {
	BundleID string `json:"bundle_id"`
	Name     string `json:"name,omitempty"`
	Running  bool   `json:"running,omitempty"`
	PID      uint64 `json:"pid,omitempty"`
}

// ScreenshotBytes returns image bytes without writing a file. iOS uses the
// pinned idb_companion's screenshot RPC; Android uses adb exec-out screencap.
// format is "png" on both platforms today.
func (c *Client) ScreenshotBytes(ctx context.Context, platform, id string) ([]byte, string, error) {
	d, err := c.Driver(platform)
	if err != nil {
		return nil, "", err
	}
	switch platform {
	case "ios":
		idbDriver, ok := d.(interface {
			IDBScreenshot(context.Context, string) ([]byte, string, error)
		})
		if !ok {
			return nil, "", fmt.Errorf("ios driver has no screenshot_bytes support")
		}
		return idbDriver.IDBScreenshot(ctx, id)
	case "android":
		data, err := android.ScreenshotBytes(ctx, id)
		if err != nil {
			return nil, "", err
		}
		return data, "png", nil
	}
	return nil, "", ErrInvalidPlatform
}

// ListApps returns installed apps with process state where available.
// Currently iOS-only via idb_companion list_apps.
func (c *Client) ListApps(ctx context.Context, platform, id string) ([]InstalledApp, error) {
	d, err := c.Driver(platform)
	if err != nil {
		return nil, err
	}
	idbDriver, ok := d.(interface {
		IDBListApps(context.Context, string) ([]idb.AppInfo, error)
	})
	if !ok {
		return nil, fmt.Errorf("%s: list apps not supported", platform)
	}
	apps, err := idbDriver.IDBListApps(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]InstalledApp, len(apps))
	for i, a := range apps {
		out[i] = InstalledApp{BundleID: a.BundleID, Name: a.Name, Running: a.Running, PID: a.PID}
	}
	return out, nil
}

// IDBLaunch/IDBTerminate/IDBInstall/IDBUninstall are iOS-specific verbs
// backed by idb_companion. They mirror Client.Launch/Terminate/Install/Uninstall
// but use the companion RPCs instead of simctl. Other platforms return an error.
func (c *Client) IDBLaunch(ctx context.Context, platform, id, bundle string) (string, error) {
	d, err := c.Driver(platform)
	if err != nil {
		return "", err
	}
	v, ok := d.(interface {
		IDBLaunch(context.Context, string, string) (string, error)
	})
	if !ok {
		return "", fmt.Errorf("%s: idb launch not supported", platform)
	}
	return v.IDBLaunch(ctx, id, bundle)
}

func (c *Client) IDBTerminate(ctx context.Context, platform, id, bundle string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	v, ok := d.(interface {
		IDBTerminate(context.Context, string, string) error
	})
	if !ok {
		return fmt.Errorf("%s: idb terminate not supported", platform)
	}
	return v.IDBTerminate(ctx, id, bundle)
}

func (c *Client) IDBInstall(ctx context.Context, platform, id, appPath string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	v, ok := d.(interface {
		IDBInstall(context.Context, string, string) error
	})
	if !ok {
		return fmt.Errorf("%s: idb install not supported", platform)
	}
	return v.IDBInstall(ctx, id, appPath)
}

func (c *Client) IDBUninstall(ctx context.Context, platform, id, bundle string) error {
	d, err := c.Driver(platform)
	if err != nil {
		return err
	}
	v, ok := d.(interface {
		IDBUninstall(context.Context, string, string) error
	})
	if !ok {
		return fmt.Errorf("%s: idb uninstall not supported", platform)
	}
	return v.IDBUninstall(ctx, id, bundle)
}
