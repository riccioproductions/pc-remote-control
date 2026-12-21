// Centralina di PC Remote Control: un solo programma, senza file di configurazione.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	p "pcremote/internal"
	"pcremote/internal/hub"
	"pcremote/internal/rete"
)

func main() {
	dir := flag.String("dati", "/dati", "cartella dei dati")
	nome := flag.String("nome", "telecomando", "nome nella rete Tailscale")
	prova := flag.String("prova", "", "solo sviluppo: serve l'app su questo indirizzo locale (127.0.0.1:porta), senza Tailscale")
	flag.Parse()
	if err := avvia(*dir, *nome, *prova); err != nil {
		log.Fatal(err)
	}
}

type reteFinta string

func (r reteFinta) Stato() hub.StatoRete {
	return hub.StatoRete{Fase: "pronta", URL: "http://" + string(r)}
}
func (reteFinta) Chi(context.Context, string) string { return "iPhone di prova" }

func avvia(dir, nome, prova string) error {
	if err := os.MkdirAll(filepath.Join(dir, "tailscale"), 0o700); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var ts *rete.Tailscale
	var r hub.Rete
	if prova == "" {
		ts = rete.Nuova(filepath.Join(dir, "tailscale"), nome)
		r = ts
	} else {
		a, err := net.ResolveTCPAddr("tcp", prova)
		if err != nil || !a.IP.IsLoopback() {
			log.Fatal("-prova accetta solo indirizzi locali (127.0.0.1:porta)")
		}
		r = reteFinta(prova)
	}
	h, err := hub.Nuovo(filepath.Join(dir, "centralina.json"), r)
	if err != nil {
		return err
	}
	h.Riapri = os.Getenv("RIAPRI_CONFIGURAZIONE") == "si"

	server := func(porta int, x http.Handler) *http.Server {
		return &http.Server{Addr: ":" + strconv.Itoa(porta), Handler: x, ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout: 20 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: time.Minute}
	}
	fine := make(chan error, 4)
	pagina, pc := server(p.PortaPagina, h.Pagina()), server(p.PortaPC, h.PerPC())
	pc.TLSConfig = h.TLS()
	go func() { fine <- ascolta(pagina) }()
	go func() { fine <- ascolta(pc) }()
	go func() { fine <- rispondiRicerche() }()
	go h.Sorveglia(ctx)
	go func() {
		if ts != nil {
			fine <- ts.Servi(ctx, h.PerTelefoni())
			return
		}
		app := server(0, h.PerTelefoni())
		app.Addr = prova
		fine <- app.ListenAndServe()
	}()
	log.Printf("centralina avviata: apri http://INDIRIZZO-DEL-NAS:%d", p.PortaPagina)
	select {
	case <-ctx.Done():
		time.Sleep(200 * time.Millisecond)
		return nil
	case err := <-fine:
		return err
	}
}

// ascolta usa solo IPv4, che nelle reti di casa non è raggiungibile da Internet.
func ascolta(s *http.Server) error {
	l, err := net.Listen("tcp4", s.Addr)
	if err != nil {
		return err
	}
	if s.TLSConfig != nil {
		return s.ServeTLS(l, "", "")
	}
	return s.Serve(l)
}

// rispondiRicerche permette all'installer Windows di trovare la centralina senza scrivere IP.
func rispondiRicerche() error {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{Port: p.PortaPC})
	if err != nil {
		return err
	}
	out, _ := json.Marshal(p.Risposta{V: 1, Porta: p.PortaPC})
	b := make([]byte, 64)
	for {
		n, da, err := c.ReadFromUDP(b)
		if err != nil {
			return err
		}
		if string(b[:n]) == p.Ricerca && (da.IP.IsPrivate() || da.IP.IsLoopback()) {
			c.WriteToUDP(out, da)
		}
	}
}
