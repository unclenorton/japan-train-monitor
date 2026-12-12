//go:build !linux

package main

import "errors"

func openScreen(string) (*screen, error) {
	return nil, errors.New("framebuffer requires Linux, omit -fb for web preview")
}
