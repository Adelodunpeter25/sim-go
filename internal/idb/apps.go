package idb

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	gen "github.com/Adelodunpeter25/sim-go/internal/idb/gen"
)

// AppInfo is one installed app from idb list_apps.
type AppInfo struct {
	BundleID string
	Name     string
	Running  bool
	PID      uint64
}

// Screenshot returns PNG/JPEG bytes plus the companion's format string.
func (s *Session) Screenshot(ctx context.Context) ([]byte, string, error) {
	resp, err := s.client.Screenshot(ctx, &gen.ScreenshotRequest{})
	if err != nil {
		return nil, "", fmt.Errorf("idb screenshot: %w", err)
	}
	return resp.GetImageData(), resp.GetImageFormat(), nil
}

// ListApps returns all installed apps, including system apps.
func (s *Session) ListApps(ctx context.Context) ([]AppInfo, error) {
	resp, err := s.client.ListApps(ctx, &gen.ListAppsRequest{})
	if err != nil {
		return nil, fmt.Errorf("idb list_apps: %w", err)
	}
	out := make([]AppInfo, 0, len(resp.GetApps()))
	for _, a := range resp.GetApps() {
		out = append(out, AppInfo{
			BundleID: a.GetBundleId(),
			Name:     a.GetName(),
			Running:  a.GetProcessState() == gen.InstalledAppInfo_RUNNING,
			PID:      a.GetProcessIdentifier(),
		})
	}
	return out, nil
}

// Launch starts an app by bundle ID and returns the companion's combined
// process output. wait=true asks idb to wait for the process to exit (which
// would block agents), so sim-go always launches without waiting.
func (s *Session) Launch(ctx context.Context, bundle string) (string, error) {
	stream, err := s.client.Launch(ctx)
	if err != nil {
		return "", fmt.Errorf("idb launch stream: %w", err)
	}
	start := &gen.LaunchRequest{
		Control: &gen.LaunchRequest_Start_{Start: &gen.LaunchRequest_Start{
			BundleId:            bundle,
			ForegroundIfRunning: true,
		}},
	}
	if err := stream.Send(start); err != nil {
		_ = stream.CloseSend()
		return "", fmt.Errorf("idb launch send: %w", err)
	}
	// Send Stop so idb knows the request sequence is complete, then drain
	// responses until EOF (the launch itself is fire-and-forget).
	if err := stream.Send(&gen.LaunchRequest{Control: &gen.LaunchRequest_Stop_{Stop: &gen.LaunchRequest_Stop{}}}); err != nil {
		_ = stream.CloseSend()
		return "", fmt.Errorf("idb launch stop: %w", err)
	}
	var out bytes.Buffer
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out.String(), fmt.Errorf("idb launch: %w", err)
		}
		if o := resp.GetOutput(); o != nil {
			out.Write(o.GetData())
			out.WriteByte('\n')
		}
	}
	return strings.TrimSpace(out.String()), nil
}

// Terminate stops an app by bundle ID.
func (s *Session) Terminate(ctx context.Context, bundle string) error {
	_, err := s.client.Terminate(ctx, &gen.TerminateRequest{BundleId: bundle})
	if err != nil {
		return fmt.Errorf("idb terminate %s: %w", bundle, err)
	}
	return nil
}

// Uninstall removes an app by bundle ID.
func (s *Session) Uninstall(ctx context.Context, bundle string) error {
	_, err := s.client.Uninstall(ctx, &gen.UninstallRequest{BundleId: bundle})
	if err != nil {
		return fmt.Errorf("idb uninstall %s: %w", bundle, err)
	}
	return nil
}

// InstallApp installs a .app bundle from a local path through idb's streaming
// install RPC. The companion copies the payload itself; sim-go only sends the
// file path, so large apps do not cross the gRPC channel.
func (s *Session) InstallApp(ctx context.Context, appPath string) error {
	if _, err := os.Stat(appPath); err != nil {
		return fmt.Errorf("app path %s: %w", appPath, err)
	}
	stream, err := s.client.Install(ctx)
	if err != nil {
		return fmt.Errorf("idb install stream: %w", err)
	}
	reqs := []*gen.InstallRequest{
		{Value: &gen.InstallRequest_Destination_{Destination: gen.InstallRequest_APP}},
		{Value: &gen.InstallRequest_Payload{Payload: &gen.Payload{Source: &gen.Payload_FilePath{FilePath: appPath}}}},
	}
	for _, req := range reqs {
		if err := stream.Send(req); err != nil {
			_ = stream.CloseSend()
			return fmt.Errorf("idb install send: %w", err)
		}
	}
	if err := stream.CloseSend(); err != nil {
		return fmt.Errorf("idb install close: %w", err)
	}
	for {
		_, err := stream.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("idb install: %w", err)
		}
	}
}
