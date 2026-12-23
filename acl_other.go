//go:build !linux && !darwin

package main

func readACL(string) ([]byte, error) { return nil, nil }

func writeACL(string, []byte) error { return nil }
