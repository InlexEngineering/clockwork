//go:build !windows

package main

func selfInstall() installResult { return installNone }
