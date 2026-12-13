//go:build !darwin

package fsops

func tryCloneFile(_, _ string) bool {
	return false
}
