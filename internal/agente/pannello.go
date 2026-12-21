package agente

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"path"
	"strconv"
	"strings"
	"time"

	p "pcremote/internal"
	"pcremote/internal/sicurezza"
	"pcremote/web"
)

const (
	IndirizzoPannello = "127.0.0.1:47800"
	biscotto          = "pannello"
)

// Pannello è la pagina locale di Windows. Risponde solo a questo PC e solo a chi ha il gettone,
// che si trova in un file leggibile dai soli amministratori.
func (a *Agente) Pannello(gettone string) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		n := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if n == "" || n == "." || n == "index.html" {
			n = "pannello.html"
		}
		b, err := fs.ReadFile(web.Casa(), n)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(n)))
		w.Write(b)
	})
	m.HandleFunc("GET /stato", func(w http.ResponseWriter, _ *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		manda(w, 200, map[string]string{"fase": a.fase, "codice": a.codice})
	})
	m.HandleFunc("POST /indirizzo", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ IP string }
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1024))
		json.Unmarshal(b, &in)
		ip, err := netip.ParseAddr(in.IP)
		if err != nil || !ip.Is4() || !(ip.IsPrivate() || ip.IsLoopback() || reteTailscale.Contains(ip)) {
			manda(w, 400, map[string]string{"errore": "indirizzo_non_valido"})
			return
		}
		a.mu.Lock()
		a.manual = net.JoinHostPort(in.IP, strconv.Itoa(p.PortaPC))
		a.mu.Unlock()
		a.risveglia()
		manda(w, 200, struct{}{})
	})
	m.HandleFunc("POST /ricomincia", func(w http.ResponseWriter, _ *http.Request) {
		a.mu.Lock()
		revocato := a.fase == "revocato"
		a.manual = ""
		a.mu.Unlock()
		if revocato {
			if err := a.dati.Modifica(func(d *Dati) error { *d = Dati{}; return nil }); err != nil {
				manda(w, 500, map[string]string{"errore": "salvataggio_fallito"})
				return
			}
		}
		a.risveglia()
		manda(w, 200, struct{}{})
	})
	m.HandleFunc("POST /invito", func(w http.ResponseWriter, r *http.Request) {
		ctx, stop := context.WithTimeout(r.Context(), 10*time.Second)
		defer stop()
		var i p.Invito
		if err := a.firmata(ctx, a.leggi(), "/pc/invito", struct{}{}, &i); err != nil {
			manda(w, 502, map[string]string{"errore": "non_disponibile"})
			return
		}
		manda(w, 200, i)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := w.Header()
		s.Set("Cache-Control", "no-store")
		s.Set("X-Content-Type-Options", "nosniff")
		s.Set("Referrer-Policy", "no-referrer")
		s.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; "+
			"img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		o := r.Header.Get("Origin")
		if r.Host != IndirizzoPannello || (o != "" && o != "http://"+IndirizzoPannello) {
			manda(w, 403, map[string]string{"errore": "vietato"})
			return
		}
		if t := r.URL.Query().Get("t"); t != "" && sicurezza.Uguali(t, gettone) {
			http.SetCookie(w, &http.Cookie{Name: biscotto, Value: gettone, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		c, err := r.Cookie(biscotto)
		if err != nil || !sicurezza.Uguali(c.Value, gettone) {
			manda(w, 403, map[string]string{"errore": "vietato"})
			return
		}
		m.ServeHTTP(w, r)
	})
}

func (a *Agente) risveglia() {
	select {
	case a.sveglia <- struct{}{}:
	default:
	}
}

func manda(w http.ResponseWriter, codice int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(codice)
	json.NewEncoder(w).Encode(v)
}
