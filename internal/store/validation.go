package store

import (
	"errors"
	"strings"
)

var ErrInvalidDeviceName = errors.New("device name cannot be empty")

func NormalizeAuthPolicy(raw string) (string, bool) {
	p := strings.ToLower(strings.TrimSpace(raw))
	switch p {
	case "trusted", "pin", "attended":
		return p, true
	default:
		return "", false
	}
}

func IsValidAuthPolicy(policy string) bool {
	_, ok := NormalizeAuthPolicy(policy)
	return ok
}

func NormalizeVideoCodec(raw string) (string, bool) {
	c := strings.ToLower(strings.TrimSpace(raw))
	switch c {
	case "auto", "av1", "hevc", "h264", "vp9", "vp8":
		return c, true
	default:
		return "", false
	}
}

func IsValidVideoCodec(codec string) bool {
	_, ok := NormalizeVideoCodec(codec)
	return ok
}

func NormalizeDevicePreferredCodec(raw string) (string, bool) {
	c := strings.ToLower(strings.TrimSpace(raw))
	if c == "" {
		return "", true
	}
	return NormalizeVideoCodec(c)
}

func IsValidDevicePreferredCodec(codec string) bool {
	_, ok := NormalizeDevicePreferredCodec(codec)
	return ok
}
