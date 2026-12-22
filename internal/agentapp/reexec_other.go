//go:build !unix

package agentapp

import "errors"

func reexecSelf(string, []string, []string) error {
	return errors.New("in-place exec restart unsupported on this platform")
}
