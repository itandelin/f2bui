package app

import "testing"

func TestDefaultListenAddressIsLocalhost(t *testing.T) {
	if DefaultListenAddress != "127.0.0.1:7845" {
		t.Fatalf("unexpected default listener: %s", DefaultListenAddress)
	}
}

func TestAcceptsExplicitPublicListenerForInstalledService(t *testing.T) {
	for _, listen := range []string{"0.0.0.0:7845", "[::]:7845"} {
		if err := validateListenAddress(listen); err != nil {
			t.Fatalf("expected %s to be accepted: %v", listen, err)
		}
	}
}

func TestAcceptsExplicitLocalListener(t *testing.T) {
	for _, listen := range []string{"127.0.0.1:7845", "localhost:7845", "[::1]:7845"} {
		if err := validateListenAddress(listen); err != nil {
			t.Fatalf("expected %s to be accepted: %v", listen, err)
		}
	}
}

func TestRejectsInvalidListener(t *testing.T) {
	for _, listen := range []string{"", "7845", "0.0.0.0"} {
		if err := validateListenAddress(listen); err == nil {
			t.Fatalf("expected %q to be rejected", listen)
		}
	}
}
