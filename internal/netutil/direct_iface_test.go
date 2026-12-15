package netutil

import (
	"net"
	"testing"
)

func TestHelpersAndVirtualFilters(t *testing.T) {
	if !IsLoopbackHost("127.0.0.1") || !IsLoopbackHost("localhost") || !IsLoopbackHost("::1") {
		t.Fatal("expected loopback hosts to be detected")
	}
	if IsLoopbackHost("43.135.129.15") || IsLoopbackHost("t.example.com") {
		t.Fatal("non-loopback host misclassified as loopback")
	}
	if !IsFakeIPRange(net.ParseIP("198.18.0.1")) || !IsFakeIPRange(net.ParseIP("198.19.255.1")) {
		t.Fatal("expected 198.18.0.0/15 to be classified as fake-ip range")
	}
	if IsFakeIPRange(net.ParseIP("192.168.1.10")) || IsFakeIPRange(net.ParseIP("43.135.129.15")) {
		t.Fatal("normal IP misclassified as fake-ip")
	}
	if !isVirtualName("utun4") || !isVirtualName("Meta") || !isVirtualName("wintun0") {
		t.Fatal("expected utun4, Meta, and wintun0 to be virtual")
	}
	if isVirtualName("en0") || isVirtualName("Ethernet") || isVirtualName("Wi-Fi") {
		t.Fatal("physical interface misclassified as virtual")
	}
}
