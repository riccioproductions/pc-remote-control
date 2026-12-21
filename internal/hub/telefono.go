package hub

import (
	"errors"
	"io/fs"
	"log"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	p "pcremote/internal"
	"pcremote/web"
)

var (
	reCodice   = regexp.MustCompile(`^[A-Z2-9]{8}$`)
	reRustDesk = regexp.MustCompile(`^[A-Za-z0-9._:-]{6,64}$`)
)

// PerTelefoni è il servizio pubblicato solo dentro la rete Tailscale (HTTPS).
func (h *Hub) PerTelefoni() http.Handler {
	m := http.NewServeMux()
	f := func(percorso string, g gestore) { m.HandleFunc(percorso, h.firmato(h.limTel, h.chiaveTelefono, g)) }
	m.HandleFunc("GET /", h.statico(web.App()))
	m.HandleFunc("POST /api/abbina", h.abbinaTelefono)
	f("GET /api/stato", h.stato)
	f("POST /api/pc/{id}/{azione}", h.azione)
	f("GET /api/telefoni", h.telefoni)
	f("POST /api/telefoni/{id}/revoca", h.revoca)
	f("POST /api/invito", func(w http.ResponseWriter, _ *http.Request, _ string, _ []byte) { h.invito(w) })
	f("POST /api/attese/{id}/approva", func(w http.ResponseWriter, r *http.Request, _ string, _ []byte) {
		h.decidi(w, r.PathValue("id"), true)
	})
	f("POST /api/attese/{id}/rifiuta", func(w http.ResponseWriter, r *http.Request, _ string, _ []byte) {
		h.decidi(w, r.PathValue("id"), false)
	})
	return protetto(h.limTel, m)
}

// statico serve i file dell'app. Il codice del QR viene riportato nel manifest: così l'icona
// aggiunta alla Home contiene il codice anche se iOS separa la memoria di Safari da quella dell'app.
func (h *Hub) statico(files fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nome := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if nome == "" || nome == "." {
			nome = "index.html"
		}
		b, err := fs.ReadFile(files, nome)
		if err != nil {
			errore(w, http.StatusNotFound, "non_trovato")
			return
		}
		tipi := map[string]string{".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8",
			".js": "text/javascript; charset=utf-8", ".json": "application/manifest+json", ".png": "image/png"}
		if c := r.URL.Query().Get("p"); reCodice.MatchString(c) {
			switch nome {
			case "index.html":
				b = []byte(strings.Replace(string(b), `href="manifest.json"`, `href="manifest.json?p=`+c+`"`, 1))
			case "manifest.json":
				b = []byte(strings.Replace(string(b), `"start_url": "./"`, `"start_url": "./?p=`+c+`"`, 1))
			}
		}
		w.Header().Set("Content-Type", tipi[path.Ext(nome)])
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(b)
	}
}

type vistaPC struct {
	ID           string `json:"id"`
	Nome         string `json:"nome"`
	Stato        string `json:"stato"` // acceso | verifica | raggiungibile | spento
	Avvio        int64  `json:"avvio"`
	Errore       string `json:"errore,omitempty"`
	Accendibile  bool   `json:"accendibile"`
	RustDesk     string `json:"rustdesk"`      // scelto a mano, può essere vuoto
	RustDeskAuto string `json:"rustdesk_auto"` // IP Tailscale rilevato
}

func (h *Hub) stato(w http.ResponseWriter, _ *http.Request, _ string, _ []byte) {
	var lista []PC
	h.dati.Leggi(func(d *Dati) { lista = slices.Clone(d.PC) })
	out := []vistaPC{}
	h.mu.Lock()
	h.guardato = time.Now()
	for _, x := range lista {
		l := h.linea(x.ID)
		v := vistaPC{ID: x.ID, Nome: x.Nome, Stato: "spento", Avvio: l.avvio, Errore: l.errore,
			Accendibile: len(x.MAC) > 0, RustDesk: x.RustDesk, RustDeskAuto: x.IPTailscale}
		switch {
		case l.collegata():
			v.Stato = "acceso"
		case !l.sondato.After(l.visto): // appena scollegato: non si afferma nulla senza un controllo
			v.Stato = "verifica"
		case l.raggiungibile:
			v.Stato = "raggiungibile"
		}
		out = append(out, v)
	}
	h.mu.Unlock()
	st := h.rete.Stato()
	avviso := ""
	if st.Scadenza != nil && time.Until(*st.Scadenza) < 30*24*time.Hour {
		avviso = "L'accesso della centralina a Tailscale scade il " + st.Scadenza.Format("02/01/2006") +
			": nel pannello Tailscale, sulla macchina «telecomando», scegli «Disable key expiry»."
	}
	rispondi(w, 200, oggetto{"pc": out, "attese": h.elencoAttese(), "avviso": avviso})
}

func (h *Hub) azione(w http.ResponseWriter, r *http.Request, tel string, b []byte) {
	pc, ok := h.pc(r.PathValue("id"))
	if !ok {
		errore(w, http.StatusNotFound, "pc_sconosciuto")
		return
	}
	az := r.PathValue("azione")
	var in struct {
		Conferma       bool
		Nome, RustDesk string
	}
	if len(b) > 0 && !decodifica(w, b, &in) {
		return
	}
	var err error
	switch az {
	case p.Spegni, p.Riavvia, "rimuovi":
		if !in.Conferma {
			errore(w, http.StatusBadRequest, "conferma_richiesta")
			return
		}
		if az == "rimuovi" {
			err = h.dati.Modifica(func(d *Dati) error {
				d.PC = slices.DeleteFunc(d.PC, func(x PC) bool { return x.ID == pc.ID })
				return nil
			})
		} else {
			err = h.comanda(r.Context(), pc.ID, az)
		}
	case p.Sospendi:
		err = h.comanda(r.Context(), pc.ID, az)
	case p.Accendi:
		if err = h.Sveglia(pc.MAC, pc.IP); err != nil {
			log.Printf("invio del segnale di accensione fallito: %v", err)
			err = errors.New("invio_fallito")
		}
	case "modifica":
		if in.RustDesk = strings.TrimSpace(in.RustDesk); in.RustDesk != "" && !reRustDesk.MatchString(in.RustDesk) {
			errore(w, http.StatusBadRequest, "rustdesk_non_valido")
			return
		}
		err = h.dati.Modifica(func(d *Dati) error {
			for i := range d.PC {
				if d.PC[i].ID == pc.ID {
					d.PC[i].Nome, d.PC[i].RustDesk = nomePulito(in.Nome, pc.Nome), in.RustDesk
				}
			}
			return nil
		})
	default:
		errore(w, http.StatusNotFound, "non_trovato")
		return
	}
	log.Printf("telefono %s (%s): %s su %q -> %v", tel, h.rete.Chi(r.Context(), r.RemoteAddr), az, pc.Nome, esito(err))
	switch {
	case err == nil:
		rispondi(w, http.StatusAccepted, oggetto{})
	case errors.Is(err, errScollegato), errors.Is(err, errOccupato):
		errore(w, http.StatusConflict, err.Error())
	case errors.Is(err, errSilenzio):
		errore(w, http.StatusGatewayTimeout, err.Error())
	default:
		errore(w, http.StatusBadGateway, err.Error())
	}
}

func esito(err error) string {
	if err == nil {
		return "ok"
	}
	return err.Error()
}

func (h *Hub) telefoni(w http.ResponseWriter, _ *http.Request, io string, _ []byte) {
	out := []oggetto{}
	h.dati.Leggi(func(d *Dati) {
		for _, t := range d.Telefoni {
			out = append(out, oggetto{"id": t.ID, "nome": t.Nome, "aggiunto": t.Aggiunto.Unix(), "questo": t.ID == io})
		}
	})
	rispondi(w, 200, oggetto{"telefoni": out})
}

func (h *Hub) revoca(w http.ResponseWriter, r *http.Request, tel string, _ []byte) {
	id := r.PathValue("id")
	trovato := false
	err := h.dati.Modifica(func(d *Dati) error {
		n := len(d.Telefoni)
		d.Telefoni = slices.DeleteFunc(d.Telefoni, func(t Telefono) bool { return t.ID == id })
		trovato = len(d.Telefoni) < n
		return nil
	})
	if err != nil || !trovato {
		errore(w, http.StatusNotFound, "telefono_sconosciuto")
		return
	}
	log.Printf("telefono %s revocato da %s", id, tel)
	rispondi(w, 200, oggetto{})
}
