//go:build !linux

package config

func preparePlatformEndpoints(map[string]any) error { return nil }
