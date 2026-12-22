package android

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// pressMap normalizes Console's interact verbs to KEYCODE_* names.
var pressMap = map[string]string{
	"home":         "KEYCODE_HOME",
	"back":         "KEYCODE_BACK",
	"lock":         "KEYCODE_POWER",
	"power":        "KEYCODE_POWER",
	"volume-up":    "KEYCODE_VOLUME_UP",
	"volume-down":  "KEYCODE_VOLUME_DOWN",
	"menu":         "KEYCODE_MENU",
	"app-switcher": "KEYCODE_APP_SWITCH",
}

func (d Driver) Press(ctx context.Context, id, button string) error {
	code, ok := pressMap[strings.ToLower(button)]
	if !ok {
		return fmt.Errorf("unknown button %q (want home|back|lock|power|volume-up|volume-down|menu|app-switcher)", button)
	}
	_, err := adb(ctx, "-s", id, "shell", "input", "keyevent", code)
	return err
}

// Normalize zeroes animation scales so screenshots and agent waits are stable.
func (d Driver) Normalize(ctx context.Context, id string) error {
	for _, kv := range [][2]string{
		{"window_animation_scale", "0"},
		{"transition_animation_scale", "0"},
		{"animator_duration_scale", "0"},
	} {
		if _, err := adb(ctx, "-s", id, "shell", "settings", "put", "global", kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

func (d Driver) Tap(ctx context.Context, id string, x, y int) error {
	_, err := adb(ctx, "-s", id, "shell", "input", "tap", itoa(x), itoa(y))
	return err
}

func (Driver) Swipe(ctx context.Context, id string, x1, y1, x2, y2, ms int) error {
	_, err := adb(ctx, "-s", id, "shell", "input", "swipe", itoa(x1), itoa(y1), itoa(x2), itoa(y2), itoa(ms))
	return err
}

func (Driver) Type(ctx context.Context, id, text string) error {
	// adb input text needs %s for spaces and breaks on special chars.
	// adb joins args and hands them to the device shell, so quote them.
	for _, chunk := range typeChunks(text) {
		escaped := strings.ReplaceAll(chunk, " ", "%s")
		if _, err := adb(ctx, "-s", id, "shell", "input", "text", shQuote(escaped)); err != nil {
			return err
		}
	}
	return nil
}

// typeChunks splits text between "%" and "s": input text reads a literal "%s"
// as a space, and offers no way to escape it.
func typeChunks(text string) []string {
	parts := strings.Split(text, "%s")
	for i := range parts {
		if i > 0 {
			parts[i] = "s" + parts[i]
		}
		if i < len(parts)-1 {
			parts[i] += "%"
		}
	}
	return parts
}

// ClearText selects all and deletes. "input keycombination" needs Android 12+;
// older devices move to the end and delete length characters.
func (Driver) ClearText(ctx context.Context, id string, length int) error {
	out, err := adb(ctx, "-s", id, "shell", "input", "keycombination", "KEYCODE_CTRL_LEFT", "KEYCODE_A")
	if err == nil && !strings.Contains(string(out), "Unknown command") && !strings.Contains(string(out), "Error") {
		_, err = adb(ctx, "-s", id, "shell", "input", "keyevent", "KEYCODE_DEL")
		return err
	}
	args := []string{"-s", id, "shell", "input", "keyevent", "KEYCODE_MOVE_END"}
	for range length {
		args = append(args, "KEYCODE_DEL")
	}
	_, err = adb(ctx, args...)
	return err
}

func (Driver) Key(ctx context.Context, id, code string) error {
	// Accepts KEYCODE_* names or numbers (e.g. KEYCODE_BACK, 82 for menu).
	if !strings.HasPrefix(code, "KEYCODE_") {
		code = "KEYCODE_" + strings.ToUpper(code)
	}
	_, err := adb(ctx, "-s", id, "shell", "input", "keyevent", code)
	return err
}

func (Driver) OpenURL(ctx context.Context, id, url string) error {
	// VIEW intents resolve to the default browser (Chrome on AOSP images),
	// which Slim disables. Fail with the typed disabled error instead of a
	// bare am-start dump when the browser package is disabled.
	if packageDisabled(ctx, id, "com.android.chrome") {
		return fmt.Errorf("%w: com.android.chrome is disabled (slim-disabled; call Restore or reboot without slim)", ErrPackageDisabled)
	}
	_, err := adb(ctx, "-s", id, "shell", "am", "start", "-W", "-a", "android.intent.action.VIEW", "-d", shQuote(url))
	return err
}

func (Driver) Screenshot(ctx context.Context, id, outPath string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	cmd := exec.CommandContext(ctx, adbPath(), "-s", id, "exec-out", "screencap", "-p")
	cmd.Stdout = f
	var serr bytes.Buffer
	cmd.Stderr = &serr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("screencap: %w: %s", err, strings.TrimSpace(serr.String()))
	}
	return nil
}

// ScreenshotBytes returns a PNG of the current screen via adb exec-out.
func ScreenshotBytes(ctx context.Context, id string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, adbPath(), "-s", id, "exec-out", "screencap", "-p")
	var out bytes.Buffer
	var serr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &serr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("screencap: %w: %s", err, strings.TrimSpace(serr.String()))
	}
	return out.Bytes(), nil
}

// shQuote single-quotes s for the device's /bin/sh.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func itoa(n int) string {
	if n < 0 {
		n = 0
	}
	return fmt.Sprint(n)
}
