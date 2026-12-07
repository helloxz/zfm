//go:build !windows

package fsops

func recycleBinDirsPlatform() []string {
	return nil
}
