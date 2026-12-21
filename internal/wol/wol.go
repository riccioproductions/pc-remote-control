// Package wol crea e invia i Magic Packet di Wake-on-LAN.
package wol

import (
	"bytes"
	"errors"
	"net"
	"net/netip"
)

// Pacchetto: 6 byte 0xFF seguiti da 16 volte il MAC (102 byte).
func Pacchetto(mac string) ([]byte, error) {
	m, err := net.ParseMAC(mac)
	if err != nil {
		return nil, err
	}
	if len(m) != 6 {
		return nil, errors.New("MAC non valido")
	}
	return append(bytes.Repeat([]byte{0xff}, 6), bytes.Repeat(m, 16)...), nil
}

// Broadcast calcola l'indirizzo broadcast di una rete IPv4.
func Broadcast(p netip.Prefix) netip.Addr {
	a := p.Addr().As4()
	for i := p.Bits(); i < 32; i++ {
		a[i/8] |= 1 << (7 - i%8)
	}
	return netip.AddrFrom4(a)
}

// percorso: da quale indirizzo locale inviare e a quale broadcast.
type percorso struct{ da, a netip.Addr }

// scegli preferisce le reti locali che contengono un IP noto del PC; altrimenti le usa tutte.
func scegli(reti []netip.Prefix, ipPC []string) []percorso {
	var giuste, tutte []percorso
	for _, r := range reti {
		if !r.Addr().Is4() || r.Addr().IsLoopback() || r.Addr().IsLinkLocalUnicast() || r.Bits() > 30 {
			continue
		}
		p := percorso{r.Addr(), Broadcast(r)}
		tutte = append(tutte, p)
		for _, s := range ipPC {
			if ip, err := netip.ParseAddr(s); err == nil && r.Contains(ip) {
				giuste = append(giuste, p)
				break
			}
		}
	}
	if len(giuste) > 0 {
		return giuste
	}
	return tutte
}

// Invia manda il segnale di accensione a tutti i MAC del PC.
func Invia(mac, ipPC []string) error {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	var reti []netip.Prefix
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			reti = append(reti, p)
		}
	}
	inviati, ultimo := 0, errors.New("nessuna scheda di rete utilizzabile o MAC sconosciuto")
	for _, p := range scegli(reti, ipPC) {
		// Collegarsi all'IP locale forza l'uscita dalla scheda giusta.
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: p.da.AsSlice()})
		if err != nil {
			ultimo = err
			continue
		}
		for _, m := range mac {
			b, err := Pacchetto(m)
			if err != nil {
				ultimo = err
				continue
			}
			for _, porta := range []int{9, 7} {
				if _, err := c.WriteToUDP(b, &net.UDPAddr{IP: p.a.AsSlice(), Port: porta}); err != nil {
					ultimo = err
				} else {
					inviati++
				}
			}
		}
		c.Close()
	}
	if inviati == 0 {
		return ultimo
	}
	return nil
}
