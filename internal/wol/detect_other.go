//go:build !windows

package wol

func collectLocalInterfaceCandidates() ([]interfaceCandidate, error) {
	return collectStdlibInterfaceCandidates()
}
