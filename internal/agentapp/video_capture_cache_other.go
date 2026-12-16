//go:build !darwin && !windows && !linux

package agentapp

type sessionVideoCaptureCache struct{}

func (c *sessionVideoCaptureCache) Release() {}
