//go:build !darwin && !windows

package platform

import (
	"fmt"
	"os/exec"
	"strings"
)

func SupportsSystemOpenWithDialog() bool {
	return false
}

func showSystemOpenWithDialogPlatform(_ string) error {
	return fmt.Errorf("system open-with dialog is not supported on this platform")
}

func writeClipboardTextPlatform(text string) error {
	for _, tool := range [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}} {
		if bin, err := exec.LookPath(tool[0]); err == nil {
			cmd := exec.Command(bin, tool[1:]...)
			cmd.Stdin = strings.NewReader(text)
			return cmd.Run()
		}
	}
	return fmt.Errorf("no clipboard command available")
}

func listInstalledAppsPlatform() ([]InstalledApp, error) {
	return nil, nil
}

func openWithAppsForFilePlatform(_ string) ([]InstalledApp, bool, error) {
	return nil, false, nil
}

func pickOpenWithAppPlatform(_ string) (string, error) {
	return "", ErrPickAppUnsupported
}
