// Package rete collega la centralina a Tailscale (libreria tsnet, dentro lo stesso programma).
package rete

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/envknob"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tsnet"

	"pcremote/internal/hub"
)

type Tailscale struct {
	srv *tsnet.Server
	lc  *local.Client
	mu  sync.Mutex
	st  hub.StatoRete
}

func Nuova(cartella, nome string) *Tailscale {
	envknob.SetNoLogsNoSupport() // nessun log tecnico inviato a Tailscale
	return &Tailscale{st: hub.StatoRete{Fase: "avvio"}, srv: &tsnet.Server{
		Dir: cartella, Hostname: nome, Logf: func(string, ...any) {},
		// Il link di accesso compare nella pagina di configurazione, non nei log.
		UserLogf: func(string, ...any) {},
	}}
}

func (t *Tailscale) Stato() hub.StatoRete { t.mu.Lock(); defer t.mu.Unlock(); return t.st }

func (t *Tailscale) imposta(s hub.StatoRete) {
	t.mu.Lock()
	cambiata := t.st.Fase != s.Fase
	t.st = s
	t.mu.Unlock()
	if cambiata {
		log.Printf("Tailscale: %s", s.Fase)
	}
}

func (t *Tailscale) Chi(ctx context.Context, addr string) string {
	t.mu.Lock()
	lc := t.lc
	t.mu.Unlock()
	if lc == nil {
		return ""
	}
	ctx, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	w, err := lc.WhoIs(ctx, addr)
	if err != nil || w.Node == nil {
		return ""
	}
	return w.Node.ComputedName
}

// calcola traduce lo stato di Tailscale nella fase da mostrare all'utente.
func calcola(st *ipnstate.Status) hub.StatoRete {
	switch {
	case st.BackendState == "NeedsLogin" || st.BackendState == "NeedsMachineAuth":
		return hub.StatoRete{Fase: "accesso", Accesso: st.AuthURL}
	case st.BackendState != "Running":
		return hub.StatoRete{Fase: "avvio"}
	case len(st.CertDomains) == 0:
		return hub.StatoRete{Fase: "https"}
	}
	s := hub.StatoRete{Fase: "pronta", URL: "https://" + strings.TrimSuffix(st.CertDomains[0], ".")}
	if st.Self != nil {
		s.Scadenza = st.Self.KeyExpiry
	}
	return s
}

// Servi pubblica il servizio per i telefoni appena Tailscale e HTTPS sono pronti.
func (t *Tailscale) Servi(ctx context.Context, h http.Handler) error {
	if err := t.srv.Start(); err != nil {
		return err
	}
	defer t.srv.Close()
	lc, err := t.srv.LocalClient()
	if err != nil {
		return err
	}
	t.mu.Lock()
	t.lc = lc
	t.mu.Unlock()
	finito := make(chan error, 1)
	avviato := false
	for {
		if st, err := lc.StatusWithoutPeers(ctx); err == nil {
			s := calcola(st)
			if s.Fase == "pronta" && !avviato {
				// Il certificato si ottiene prima di mostrare il QR: la prima apertura è subito veloce.
				c, stop := context.WithTimeout(ctx, 2*time.Minute)
				_, _, err := lc.CertPair(c, strings.TrimPrefix(s.URL, "https://"))
				stop()
				if err != nil {
					log.Printf("certificato HTTPS non ancora disponibile: %v", err)
					s = hub.StatoRete{Fase: "certificato"}
				} else if ln, err := t.srv.ListenTLS("tcp", ":443"); err != nil {
					log.Printf("HTTPS non ancora disponibile: %v", err)
					s = hub.StatoRete{Fase: "certificato"}
				} else {
					avviato = true
					srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second,
						ReadTimeout: 20 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: time.Minute,
						ErrorLog: log.New(muto{}, "", 0)}
					go func() { finito <- srv.Serve(ln) }()
				}
			}
			t.imposta(s)
		}
		attesa := 2 * time.Second
		if avviato {
			attesa = 30 * time.Second
		}
		select {
		case <-ctx.Done():
			return nil
		case err := <-finito:
			return errors.Join(errors.New("servizio HTTPS terminato"), err)
		case <-time.After(attesa):
		}
	}
}

type muto struct{}

func (muto) Write(b []byte) (int, error) { return len(b), nil }
