package agente

import (
	"net"
	"net/netip"
	"strings"

	p "pcremote/internal"
)

var reteTailscale = netip.MustParsePrefix("100.64.0.0/10")

// schede virtuali: il loro MAC non serve ad accendere il PC.
var virtuali = []string{"vethernet", "virtual", "vmware", "loopback", "tailscale", "bluetooth", "wsl", "hyper-v", "docker", "vpn"}

// Schede rileva MAC, IP di casa e IP Tailscale; le schede via cavo hanno la precedenza.
func Schede() (out p.Presenza) {
	ifs, err := net.Interfaces()
	if err != nil {
		return
	}
	var wifiMAC, wifiIP []string
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		var privati []string
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			n, err := netip.ParsePrefix(a.String())
			if err != nil || !n.Addr().Is4() {
				continue
			}
			if reteTailscale.Contains(n.Addr()) && strings.Contains(strings.ToLower(i.Name), "tailscale") {
				out.IPTailscale = n.Addr().String()
			} else if n.Addr().IsPrivate() {
				privati = append(privati, n.Addr().String())
			}
		}
		if len(i.HardwareAddr) != 6 || len(privati) == 0 || virtuale(i.Name) {
			continue
		}
		if n := strings.ToLower(i.Name); strings.Contains(n, "wi-fi") || strings.Contains(n, "wireless") || strings.Contains(n, "wlan") {
			wifiMAC, wifiIP = append(wifiMAC, i.HardwareAddr.String()), append(wifiIP, privati...)
		} else {
			out.MAC, out.IP = append(out.MAC, i.HardwareAddr.String()), append(out.IP, privati...)
		}
	}
	if len(out.MAC) == 0 {
		out.MAC, out.IP = wifiMAC, wifiIP
	}
	return
}

func virtuale(nome string) bool {
	nome = strings.ToLower(nome)
	for _, v := range virtuali {
		if strings.Contains(nome, v) {
			return true
		}
	}
	return false
}
