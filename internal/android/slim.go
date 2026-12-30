package android

import (
	"context"
	"fmt"
	"strings"

	"github.com/Adelodunpeter25/sim-go/internal/slim"
)

// Slim disables slim.AndroidPackages. Packages this image lacks, or that are
// already disabled, are skipped; an unreachable device is an error.
func (Driver) Slim(ctx context.Context, id string) error {
	return forEachPackage(ctx, id, "pm disable-user --user 0")
}

// Restore enables them again; enabling an enabled package is harmless.
func (Driver) Restore(ctx context.Context, id string) error {
	return forEachPackage(ctx, id, "pm enable")
}

// forEachPackage runs cmd on every slim package in one adb shell: one adb
// process per package made this the slowest part of a boot. pm fails for
// packages the image lacks, so only adb itself can fail here.
func forEachPackage(ctx context.Context, id, cmd string) error {
	script := fmt.Sprintf("for p in %s; do %s $p; done; exit 0", strings.Join(slim.AndroidPackages, " "), cmd)
	_, err := adb(ctx, "-s", id, "shell", script)
	return err
}
