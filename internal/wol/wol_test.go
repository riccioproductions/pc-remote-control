package wol

import (
	"bytes"
	"net/netip"
	"testing"
)

func TestPacchetto(t *testing.T) {
	b, err := Pacchetto("AA-BB-CC-DD-EE-FF")
	if err != nil || len(b) != 102 || !bytes.Equal(b[96:], []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}) {
		t.Fatalf("%x %v", b, err)
	}
	for _, m := range []string{"", "zz", "00:11:22:33:44", "00:11:22:33:44:55:66:77"} {
		if _, err := Pacchetto(m); err == nil {
			t.Errorf("accettato MAC %q", m)
		}
	}
}

func TestScegliRete(t *testing.T) {
	reti := []netip.Prefix{
		netip.MustParsePrefix("127.0.0.1/8"), netip.MustParsePrefix("172.17.0.1/16"),
		netip.MustParsePrefix("192.168.1.20/24"), netip.MustParsePrefix("100.64.0.9/32"),
	}
	p := scegli(reti, []string{"192.168.1.10"})
	if len(p) != 1 || p[0].a.String() != "192.168.1.255" || p[0].da.String() != "192.168.1.20" {
		t.Fatalf("%v", p)
	}
	if p = scegli(reti, nil); len(p) != 2 {
		t.Fatalf("senza IP noto deve usare tutte le reti: %v", p)
	}
	if b := Broadcast(netip.MustParsePrefix("10.1.4.7/22")); b.String() != "10.1.7.255" {
		t.Fatal(b)
	}
}
