package browser

import (
	"fmt"
	"log"
	"os/exec"
	"runtime"
)

// LaunchWindow opens a URL in Chromium app mode or kiosk mode.
// If Chromium is not available, falls back to the default browser.
func LaunchWindow(url string, kiosk bool) {
	if runtime.GOOS == "linux" {
		launchLinux(url, kiosk)
		return
	}
	// Fallback for other platforms: open default browser.
	openDefaultBrowser(url)
}

func launchLinux(url string, kiosk bool) {
	chromiumPaths := []string{
		"/usr/bin/chromium",
		"/usr/bin/chromium-browser",
		"/usr/bin/google-chrome",
		"/usr/bin/google-chrome-stable",
		"/snap/bin/chromium",
	}

	var chromePath string
	for _, p := range chromiumPaths {
		if _, err := exec.LookPath(p); err == nil {
			chromePath = p
			break
		}
	}

	if chromePath == "" {
		log.Println("Chromium not found, falling back to default browser")
		openDefaultBrowser(url)
		return
	}

	args := []string{
		"--app=" + url,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-dev-shm-usage",
		"--disable-gpu",
	}
	if kiosk {
		args = append([]string{"--kiosk"}, args...)
	}

	cmd := exec.Command(chromePath, args...)
	cmd.Stdout = nil
	cmd.Stderr = nil

	if err := cmd.Start(); err != nil {
		log.Printf("failed to launch Chromium: %v", err)
		openDefaultBrowser(url)
		return
	}

	log.Printf("launched %s (kiosk=%v)", chromePath, kiosk)
}

func openDefaultBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		log.Printf("unknown platform, cannot open browser: %s", url)
		return
	}
	if err := cmd.Start(); err != nil {
		log.Printf("failed to open browser: %v", err)
	}
}

// Ensure fmt is used.
var _ = fmt.Sprintf
