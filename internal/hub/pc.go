package hub

import (
	"bufio"
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	p "pcremote/internal"
	"pcremote/internal/sicurezza"
)

// ---------- lato PC ----------

// PerPC è il servizio usato dai PC (TLS, rete di casa).
func (h *Hub) PerPC() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /pc/inizio", h.pcInizio)
	m.HandleFunc("POST /pc/rivela", h.pcRivela)
	m.HandleFunc("POST /pc/esito", h.pcEsito)
	m.HandleFunc("POST /pc/attendi", h.firmato(h.limPC, h.chiavePC, h.pcAttendi))
	m.HandleFunc("POST /pc/ricevuto", h.firmato(h.limPC, h.chiavePC, h.pcRicevuto))
	m.HandleFunc("POST /pc/invito", h.firmato(h.limPC, h.chiavePC,
		func(w http.ResponseWriter, _ *http.Request, _ string, _ []byte) { h.invito(w) }))
	return protetto(h.limPC, soloCasa(m))
}

func (h *Hub) scadute() { // con h.mu bloccato
	for id, a := range h.attese {
		if time.Since(a.nata) > durataInvito {
			delete(h.attese, id)
		}
	}
}

func (h *Hub) pcInizio(w http.ResponseWriter, r *http.Request) {
	var in p.Inizio
	if !leggi(w, r, &in) {
		return
	}
	if len(in.Impegno) != 64 {
		errore(w, 400, "richiesta_non_valida")
		return
	}
	a := &attesa{id: sicurezza.Casuale(16), nome: nomePulito(in.Nome, "PC"), impegno: in.Impegno,
		nonceHub: sicurezza.Casuale(16), stato: p.InAttesa, nata: time.Now()}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.scadute()
	// Anche i tentativi falliti occupano un posto fino alla scadenza: chi si mette in mezzo non può
	// ripetere l'abbinamento finché il codice di 6 cifre non coincide per caso.
	if len(h.attese) >= maxAttese {
		errore(w, http.StatusTooManyRequests, "troppe_richieste_in_attesa")
		return
	}
	h.attese[a.id] = a
	rispondi(w, 200, p.Iniziato{ID: a.id, Nonce: a.nonceHub})
}

func (h *Hub) pcRivela(w http.ResponseWriter, r *http.Request) {
	var in p.Rivela
	if !leggi(w, r, &in) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.attese[in.ID]
	if a == nil || a.noncePC != "" || !sicurezza.Uguali(p.Impegno(in.Nonce), a.impegno) {
		if a != nil && a.noncePC == "" {
			a.impegno = "" // bruciato: nessun nonce può più andare bene
		}
		errore(w, http.StatusForbidden, "abbinamento_non_valido")
		return
	}
	a.noncePC = in.Nonce
	a.codice = p.CodiceConferma(h.impronta, a.noncePC, a.nonceHub)
	log.Printf("il PC %q chiede di essere abbinato", a.nome)
	rispondi(w, 200, oggetto{})
}

func (h *Hub) pcEsito(w http.ResponseWriter, r *http.Request) {
	var in p.Rivela
	if !leggi(w, r, &in) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.scadute()
	a := h.attese[in.ID]
	if a == nil || a.noncePC == "" || !sicurezza.Uguali(in.Nonce, a.noncePC) {
		rispondi(w, 200, p.Esito{Stato: p.Rifiutato})
		return
	}
	rispondi(w, 200, p.Esito{Stato: a.stato, PC: a.pc, Chiave: a.chiave})
}

type inAttesa struct {
	ID     string `json:"id"`
	Nome   string `json:"nome"`
	Codice string `json:"codice"`
}

func (h *Hub) elencoAttese() []inAttesa {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.scadute()
	out := []inAttesa{}
	for _, a := range h.attese {
		if a.codice != "" && a.stato == p.InAttesa {
			out = append(out, inAttesa{a.id, a.nome, a.codice})
		}
	}
	slices.SortFunc(out, func(a, b inAttesa) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (h *Hub) decidi(w http.ResponseWriter, id string, approva bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.scadute()
	a := h.attese[id]
	if a == nil || a.codice == "" || a.stato != p.InAttesa {
		errore(w, http.StatusNotFound, "richiesta_scaduta")
		return
	}
	if !approva {
		a.stato = p.Rifiutato
		rispondi(w, 200, oggetto{})
		return
	}
	n := PC{ID: sicurezza.Casuale(8), Nome: a.nome, Chiave: sicurezza.Casuale(32), Aggiunto: time.Now()}
	if err := h.dati.Modifica(func(d *Dati) error { d.PC = append(d.PC, n); return nil }); err != nil {
		log.Printf("salvataggio fallito: %v", err)
		errore(w, 500, "salvataggio_fallito")
		return
	}
	a.stato, a.pc, a.chiave = p.Approvato, n.ID, n.Chiave
	log.Printf("PC abbinato: %s (%s)", n.Nome, n.ID)
	rispondi(w, 200, oggetto{})
}

func (h *Hub) linea(id string) *linea { // con h.mu bloccato
	l := h.linee[id]
	if l == nil {
		l = &linea{comandi: make(chan p.Comando)}
		h.linee[id] = l
	}
	return l
}

func (l *linea) collegata() bool { return l.aperte > 0 || time.Since(l.visto) < tolleranza }

// pcAttendi tiene aperta la richiesta del PC finché non c'è un comando (o scade il tempo).
func (h *Hub) pcAttendi(w http.ResponseWriter, r *http.Request, id string, b []byte) {
	var in p.Presenza
	if !decodifica(w, b, &in) {
		return
	}
	if err := h.aggiornaRete(id, in); err != nil {
		log.Printf("salvataggio fallito: %v", err)
	}
	h.mu.Lock()
	l := h.linea(id)
	l.aperte++
	l.visto, l.avvio, l.errore = time.Now(), in.Avvio, nomeErrore(in.Errore)
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		l.aperte--
		l.visto = time.Now()
		h.mu.Unlock()
	}()
	select {
	case c := <-l.comandi:
		rispondi(w, 200, c)
	case <-time.After(p.AttesaMaxSec * time.Second):
		rispondi(w, 200, p.Comando{})
	case <-r.Context().Done():
	}
}

func nomeErrore(s string) string {
	if r := []rune(s); len(r) > 200 {
		return string(r[:200])
	}
	return s
}

func validi(in []string, ok func(string) bool) []string {
	var out []string
	for _, s := range in {
		if ok(s) && len(out) < 8 {
			out = append(out, s)
		}
	}
	return out
}

// aggiornaRete salva MAC e IP quando cambiano: nessuno deve più scriverli a mano.
func (h *Hub) aggiornaRete(id string, in p.Presenza) error {
	mac := validi(in.MAC, func(s string) bool { m, e := net.ParseMAC(s); return e == nil && len(m) == 6 })
	ip := validi(in.IP, func(s string) bool { a, e := netip.ParseAddr(s); return e == nil && a.Is4() && a.IsPrivate() })
	ts := ""
	if a, err := netip.ParseAddr(in.IPTailscale); err == nil && reteTailscale.Contains(a) {
		ts = a.String()
	}
	pc, ok := h.pc(id)
	if !ok {
		return nil
	}
	// Valori vuoti (rete non ancora pronta) non cancellano quelli buoni.
	if len(mac) == 0 {
		mac = pc.MAC
	}
	if len(ip) == 0 {
		ip = pc.IP
	}
	if ts == "" {
		ts = pc.IPTailscale
	}
	if slices.Equal(mac, pc.MAC) && slices.Equal(ip, pc.IP) && ts == pc.IPTailscale {
		return nil
	}
	return h.dati.Modifica(func(d *Dati) error {
		i := slices.IndexFunc(d.PC, func(x PC) bool { return x.ID == id })
		if i < 0 {
			return nil
		}
		nuovo := &d.PC[i]
		nuovo.MAC, nuovo.IP, nuovo.IPTailscale = mac, ip, ts
		if len(pc.MAC) > 0 {
			return nil
		}
		// Prima presenza dopo un nuovo abbinamento: se è lo stesso PC di prima, sostituisce il vecchio.
		for j := range d.PC {
			v := d.PC[j]
			if v.ID != id && slices.ContainsFunc(v.MAC, func(m string) bool { return slices.Contains(mac, m) }) {
				nuovo.Nome, nuovo.RustDesk = v.Nome, v.RustDesk
				d.PC = slices.Delete(d.PC, j, j+1)
				break
			}
		}
		return nil
	})
}

func (h *Hub) pcRicevuto(w http.ResponseWriter, _ *http.Request, id string, b []byte) {
	var in p.Comando
	if !decodifica(w, b, &in) {
		return
	}
	h.mu.Lock()
	c := h.conferme[id+":"+in.ID]
	delete(h.conferme, id+":"+in.ID)
	h.mu.Unlock()
	if c == nil {
		// Comando scaduto o non inviato da noi: il PC non deve eseguirlo.
		errore(w, http.StatusGone, "comando_scaduto")
		return
	}
	close(c)
	rispondi(w, 200, oggetto{})
}

var (
	errScollegato = errors.New("pc_non_collegato")
	errOccupato   = errors.New("comando_in_corso")
	errSilenzio   = errors.New("nessuna_conferma")
)

// comanda consegna il comando al PC e torna solo quando il PC conferma di averlo ricevuto.
func (h *Hub) comanda(ctx context.Context, id, azione string) error {
	c := p.Comando{ID: sicurezza.Casuale(8), Azione: azione}
	ok := make(chan struct{})
	h.mu.Lock()
	l := h.linea(id)
	switch {
	case !l.collegata():
		h.mu.Unlock()
		return errScollegato
	case l.occupata:
		h.mu.Unlock()
		return errOccupato
	}
	l.occupata = true
	h.conferme[id+":"+c.ID] = ok
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		l.occupata = false
		delete(h.conferme, id+":"+c.ID)
		h.mu.Unlock()
	}()
	ctx, stop := context.WithTimeout(ctx, 8*time.Second)
	defer stop()
	select {
	case l.comandi <- c:
	case <-ctx.Done():
		return errScollegato
	}
	select {
	case <-ok:
		return nil
	case <-ctx.Done():
		return errSilenzio
	}
}

// ---------- raggiungibilità dei PC scollegati ----------

// Sorveglia controlla se i PC scollegati rispondono comunque in rete, solo mentre qualcuno guarda.
func (h *Hub) Sorveglia(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(4 * time.Second):
			h.controlla()
		}
	}
}

func (h *Hub) controlla() {
	h.mu.Lock()
	inUso := time.Since(h.guardato) < 30*time.Second
	h.mu.Unlock()
	if !inUso {
		return
	}
	var lista []PC
	h.dati.Leggi(func(d *Dati) { lista = slices.Clone(d.PC) })
	var wg sync.WaitGroup
	for _, x := range lista {
		h.mu.Lock()
		su := h.linea(x.ID).collegata()
		h.mu.Unlock()
		if su {
			continue
		}
		wg.Go(func() {
			inizio := time.Now()
			ok := slices.ContainsFunc(x.IP, func(ip string) bool { return h.Sonda(ip, x.MAC) })
			h.mu.Lock()
			l := h.linea(x.ID)
			l.raggiungibile, l.sondato = ok, inizio
			h.mu.Unlock()
		})
	}
	wg.Wait()
}

// sonda prova alcune porte tipiche di Windows e di RustDesk: anche un rifiuto prova che il PC è acceso.
func sonda(ip string, mac []string) bool {
	esiti := make(chan bool, 4)
	for _, porta := range []string{"21118", "445", "135", "3389"} {
		go func() {
			c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, porta), 1500*time.Millisecond)
			if err == nil {
				c.Close()
			}
			esiti <- err == nil || errors.Is(err, syscall.ECONNREFUSED)
		}()
	}
	su := false
	for range 4 {
		su = <-esiti || su
	}
	return su && !altroDispositivo(ip, mac)
}

// altroDispositivo: true se quell'IP ora appartiene a una scheda diversa (IP riassegnato dal router).
func altroDispositivo(ip string, mac []string) bool {
	f, err := os.Open("/proc/net/arp")
	if err != nil {
		return false
	}
	defer f.Close()
	for s := bufio.NewScanner(f); s.Scan(); {
		c := strings.Fields(s.Text())
		if len(c) >= 4 && c[0] == ip {
			return !slices.ContainsFunc(mac, func(m string) bool { return strings.EqualFold(m, c[3]) })
		}
	}
	return false
}
