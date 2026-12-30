//go:build !windows && !linux && !darwin

package cli

func defaultHostAvailableMemory(_ uint64) (uint64, error) {
	return 0, nil
}

func defaultAvailableDiskSpace(_ string) (uint64, error) {
	return 0, nil
}

func defaultSameVolume(dirA, dirB string) bool {
	return dirA == dirB
}
