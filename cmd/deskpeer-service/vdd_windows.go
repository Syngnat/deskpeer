//go:build windows

package main

import (
	"fmt"
	"strings"

	"syngnat.top/deskpeer/internal/vdd"
	"syngnat.top/deskpeer/internal/vdd/vddsetup"
)

func installVDD(args []string) error {
	var dir string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dir":
			if i+1 >= len(args) {
				return fmt.Errorf("missing value for --dir")
			}
			i++
			dir = strings.TrimSpace(args[i])
		default:
			return fmt.Errorf("unknown vdd-install argument %q", args[i])
		}
	}
	trustedDir, err := vddsetup.ValidateTrustedDriverDir(dir)
	if err != nil {
		return err
	}
	if err := vddsetup.InstallDriver(trustedDir); err != nil {
		return err
	}
	fmt.Println("DeskPeer Virtual Display Driver installed")
	return nil
}

func uninstallVDD() error {
	if err := vddsetup.UninstallDriver(); err != nil {
		return err
	}
	fmt.Println("DeskPeer Virtual Display Driver removed")
	return nil
}

func statusVDD() error {
	st := vdd.QueryStatus()
	fmt.Printf("supported_os=%v installed=%v bundled=%v\n", st.SupportedOS, st.Installed, st.Bundled)
	return nil
}
