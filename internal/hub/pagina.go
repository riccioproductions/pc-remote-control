package hub

import (
	"net"
	"net/http"
	"strings"
	"time"

	"pcremote/internal/sicurezza"
	"pcremote/web"
)

const (
	biscotto      = "configurazione"
	riposoPadrone = 5 * time.Minute
)

// Pagina è la configurazione iniziale nella rete di casa. Si chiude da sola dopo il primo telefono,
// può usarla un solo browser alla volta e non accetta richieste provenienti da altri siti.
func (h *Hub) Pagina() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /", h.statico(web.Casa()))
	m.HandleFunc("GET /setup/stato", h.solaPagina(func(w http.ResponseWriter, _ *http.Request) {
		st := h.rete.Stato()
		var pc []string
		tel := 0
		h.dati.Leggi(func(d *Dati) {
			tel = len(d.Telefoni)
			for _, x := range d.PC {
				pc = append(pc, x.Nome)
			}
		})
		rispondi(w, 200, oggetto{"rete": st, "pc": pc, "telefoni": tel, "attese": h.elencoAttese()})
	}))
	m.HandleFunc("POST /setup/invito", h.solaPagina(func(w http.ResponseWriter, _ *http.Request) { h.invito(w) }))
	m.HandleFunc("POST /setup/attese/{id}/{scelta}", h.solaPagina(func(w http.ResponseWriter, r *http.Request) {
		h.decidi(w, r.PathValue("id"), r.PathValue("scelta") == "approva")
	}))
	return protetto(h.limPagina, soloCasa(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostLocale(r.Host) || !stessaOrigine(r) {
			errore(w, http.StatusForbidden, "origine_non_valida")
			return
		}
		m.ServeHTTP(w, r)
	})))
}

// hostLocale blocca il "DNS rebinding": un sito esterno non può spacciarsi per la centralina.
func hostLocale(host string) bool {
	if n, _, err := net.SplitHostPort(host); err == nil {
		host = n
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return true
	}
	for _, s := range []string{".local", ".lan", ".home", ".internal", ".home.arpa"} {
		if strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}

func stessaOrigine(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o == "" || o == "http://"+r.Host
}

func (h *Hub) solaPagina(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		chiusa := false
		h.dati.Leggi(func(d *Dati) { chiusa = d.Configurata })
		h.mu.Lock()
		chiusa = chiusa && !h.Riapri
		h.mu.Unlock()
		if chiusa {
			errore(w, http.StatusGone, "gia_configurata")
			return
		}
		mio := ""
		if c, err := r.Cookie(biscotto); err == nil {
			mio = c.Value
		}
		h.mu.Lock()
		ok := h.padrone != "" && sicurezza.Uguali(mio, h.padrone)
		if !ok && (h.padrone == "" || time.Since(h.padroneT) > riposoPadrone) {
			h.padrone, ok = sicurezza.Casuale(32), true
			http.SetCookie(w, &http.Cookie{Name: biscotto, Value: h.padrone, Path: "/",
				HttpOnly: true, SameSite: http.SameSiteStrictMode})
		}
		if ok {
			h.padroneT = time.Now()
		}
		h.mu.Unlock()
		if !ok {
			errore(w, http.StatusLocked, "in_uso_altrove")
			return
		}
		next(w, r)
	}
}
