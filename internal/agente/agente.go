// Package agente è il programma sul PC: si collega alla centralina, riceve i comandi e li esegue.
// Non apre porte verso la rete: è sempre il PC a chiamare.
package agente

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	p "pcremote/internal"
	"pcremote/internal/archivio"
	"pcremote/internal/sicurezza"
	"pcremote/internal/wol"
)

type Dati struct {
	Centralina string // indirizzo:porta
	Impronta   string // SHA-256 del certificato della centralina
	ID, Chiave string
}

// Sistema raccoglie ciò che dipende da Windows (finto nei test).
type Sistema struct {
	Nome     string
	Presenza func() p.Presenza
	Esegui   func(azione string) error
	Ritardo  time.Duration // tempo per far partire la risposta prima che la rete cada
}

type Agente struct {
	Trova func(ctx context.Context) []string // ricerca automatica della centralina

	sis     Sistema
	dati    *archivio.File[Dati]
	mu      sync.Mutex
	fase    string
	codice  string
	manual  string
	errore  string
	scarto  time.Duration
	sveglia chan struct{}
	http    map[string]*http.Client
}

func Nuovo(percorso string, s Sistema) (*Agente, error) {
	d, err := archivio.Apri[Dati](percorso)
	if err != nil {
		return nil, err
	}
	return &Agente{sis: s, dati: d, Trova: cerca, fase: "cerco",
		sveglia: make(chan struct{}, 1), http: map[string]*http.Client{}}, nil
}

func (a *Agente) leggi() (d Dati) { a.dati.Leggi(func(x *Dati) { d = *x }); return }

func (a *Agente) imposta(fase, codice string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fase != fase {
		log.Printf("stato: %s", fase)
	}
	a.fase, a.codice = fase, codice
}

// Avvia lavora finché ctx non termina.
func (a *Agente) Avvia(ctx context.Context) {
	for ctx.Err() == nil {
		if a.leggi().Chiave == "" {
			a.abbina(ctx)
		} else {
			a.lavora(ctx)
		}
	}
}

func (a *Agente) dormi(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-a.sveglia:
	case <-time.After(d):
	}
}

// ---------- comunicazione ----------

var (
	errRevocato = errors.New("PC rimosso dalla centralina")
	errOrario   = errors.New("orario non allineato")
)

// client accetta solo il certificato con l'impronta attesa. Con impronta vuota (solo durante
// l'abbinamento) accetta e annota quella vista: la garanzia è il codice confrontato dall'utente.
func client(impronta string, vista *string) *http.Client {
	return &http.Client{Timeout: (p.AttesaMaxSec + 10) * time.Second, Transport: &http.Transport{
		Proxy: nil, DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout: 5 * time.Second, MaxIdleConns: 2, IdleConnTimeout: 30 * time.Second,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true,
			VerifyConnection: func(s tls.ConnectionState) error {
				h := sha256.Sum256(s.PeerCertificates[0].Raw)
				f := hex.EncodeToString(h[:])
				if vista != nil && *vista == "" {
					*vista = f
				}
				if atteso := impronta; atteso != "" && !sicurezza.Uguali(f, atteso) ||
					vista != nil && *vista != f {
					return errors.New("la centralina non è quella abbinata")
				}
				return nil
			}},
	}}
}

func invia(ctx context.Context, c *http.Client, r *http.Request, out any) (http.Header, error) {
	ris, err := c.Do(r.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	defer ris.Body.Close()
	b, err := io.ReadAll(io.LimitReader(ris.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if ris.StatusCode != 200 {
		var e struct{ Errore string }
		json.Unmarshal(b, &e)
		switch e.Errore {
		case "dispositivo_sconosciuto":
			return nil, errRevocato
		case "orario":
			return ris.Header, errOrario
		}
		return nil, fmt.Errorf("risposta %d: %s", ris.StatusCode, e.Errore)
	}
	return ris.Header, json.Unmarshal(b, out)
}

func richiesta(indirizzo, percorso string, in any) (*http.Request, []byte) {
	b, _ := json.Marshal(in)
	r, _ := http.NewRequest("POST", "https://"+indirizzo+percorso, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	return r, b
}

func (a *Agente) clientDi(impronta string) *http.Client {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.http[impronta]
	if c == nil {
		c = client(impronta, nil)
		a.http[impronta] = c
	}
	return c
}

// firmata invia una richiesta firmata; se l'orologio del PC è sbagliato si allinea e riprova.
func (a *Agente) firmata(ctx context.Context, d Dati, percorso string, in, out any) error {
	k, _ := hex.DecodeString(d.Chiave)
	for tentativo := 0; ; tentativo++ {
		r, b := richiesta(d.Centralina, percorso, in)
		a.mu.Lock()
		ora := time.Now().Add(a.scarto)
		a.mu.Unlock()
		sicurezza.Firma(r, d.ID, k, b, ora)
		h, err := invia(ctx, a.clientDi(d.Impronta), r, out)
		if err == errOrario && tentativo == 0 {
			if t, e := http.ParseTime(h.Get("Date")); e == nil {
				a.mu.Lock()
				a.scarto = time.Until(t)
				a.mu.Unlock()
				continue
			}
		}
		return err
	}
}

// ---------- abbinamento ----------

func (a *Agente) candidati(ctx context.Context) []string {
	a.mu.Lock()
	m := a.manual
	a.mu.Unlock()
	if m != "" {
		return []string{m}
	}
	return a.Trova(ctx)
}

func (a *Agente) abbina(ctx context.Context) {
	a.imposta("cerco", "")
	for ctx.Err() == nil {
		for _, ind := range a.candidati(ctx) {
			stato, err := a.prova(ctx, ind)
			if err != nil {
				log.Printf("abbinamento con %s non riuscito: %v", ind, err)
				continue
			}
			if stato == p.Rifiutato {
				a.imposta("rifiutato", "")
				select { // riparte solo quando l'utente preme "Collega di nuovo"
				case <-ctx.Done():
				case <-a.sveglia:
				}
			}
			return
		}
		a.imposta("cerco", "")
		a.dormi(ctx, 4*time.Second)
	}
}

func (a *Agente) prova(ctx context.Context, ind string) (string, error) {
	impronta := ""
	c := client("", &impronta) // la prima connessione fissa l'impronta per tutte le successive
	defer c.CloseIdleConnections()
	nonce := sicurezza.Casuale(16)
	var ini p.Iniziato
	r, _ := richiesta(ind, "/pc/inizio", p.Inizio{Nome: a.sis.Nome, Impegno: p.Impegno(nonce)})
	if _, err := invia(ctx, c, r, &ini); err != nil {
		return "", err
	}
	riv := p.Rivela{ID: ini.ID, Nonce: nonce}
	r, _ = richiesta(ind, "/pc/rivela", riv)
	if _, err := invia(ctx, c, r, &struct{}{}); err != nil {
		return "", err
	}
	a.imposta("conferma", p.CodiceConferma(impronta, nonce, ini.Nonce))
	errori, scade := 0, time.Now().Add(10*time.Minute) // un codice non resta valido all'infinito
	for ctx.Err() == nil {
		if time.Now().After(scade) {
			return p.Rifiutato, nil
		}
		var e p.Esito
		r, _ = richiesta(ind, "/pc/esito", riv)
		if _, err := invia(ctx, c, r, &e); err != nil {
			if errori++; errori > 5 {
				return "", err
			}
		} else if e.Stato == p.Approvato {
			err := a.dati.Modifica(func(d *Dati) error {
				*d = Dati{Centralina: ind, Impronta: impronta, ID: e.PC, Chiave: e.Chiave}
				return nil
			})
			a.imposta("scollegato", "")
			return e.Stato, err
		} else if e.Stato == p.Rifiutato {
			return e.Stato, nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
	return "", ctx.Err()
}

// ---------- lavoro normale ----------

func (a *Agente) lavora(ctx context.Context) {
	attesa := time.Second
	for errori := 0; ctx.Err() == nil; {
		d := a.leggi()
		pr := a.sis.Presenza()
		a.mu.Lock()
		pr.Errore = a.errore
		a.mu.Unlock()
		var c p.Comando
		err := a.firmata(ctx, d, "/pc/attendi", pr, &c)
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, errRevocato):
			a.imposta("revocato", "")
			a.dormi(ctx, 10*time.Minute) // più a lungo del blocco per troppi errori: altrimenti impedirebbe di ricollegarsi
			if a.leggi().Chiave == "" {
				return
			}
			continue
		case err != nil:
			a.imposta("scollegato", "")
			if errori++; errori%5 == 0 {
				log.Printf("centralina non raggiungibile: %v", err)
				a.riTrova(ctx, d)
			}
			a.dormi(ctx, attesa)
			attesa = min(attesa*2, 10*time.Second)
			continue
		}
		errori, attesa = 0, time.Second
		a.imposta("collegato", "")
		if c.Azione != "" {
			a.esegui(ctx, d, c)
		}
	}
}

// riTrova: se il NAS ha cambiato indirizzo lo cerca di nuovo; l'impronta garantisce che sia lui.
func (a *Agente) riTrova(ctx context.Context, d Dati) {
	for _, ind := range a.Trova(ctx) {
		if ind == d.Centralina {
			continue
		}
		c, err := (&tls.Dialer{NetDialer: &net.Dialer{Timeout: 3 * time.Second},
			Config: client(d.Impronta, nil).Transport.(*http.Transport).TLSClientConfig}).DialContext(ctx, "tcp", ind)
		if err != nil {
			continue
		}
		c.Close()
		if a.dati.Modifica(func(x *Dati) error { x.Centralina = ind; return nil }) == nil {
			log.Printf("la centralina ora è su %s", ind)
			return
		}
	}
}

func (a *Agente) esegui(ctx context.Context, d Dati, c p.Comando) {
	a.mu.Lock()
	a.errore = ""
	a.mu.Unlock()
	switch c.Azione {
	case p.Spegni, p.Riavvia, p.Sospendi:
	default:
		log.Printf("comando sconosciuto ignorato: %q", c.Azione)
		return
	}
	// Si esegue solo se la centralina conferma che il comando è ancora valido.
	cx, stop := context.WithTimeout(ctx, 6*time.Second)
	err := a.firmata(cx, d, "/pc/ricevuto", p.Comando{ID: c.ID}, &struct{}{})
	stop()
	if err != nil {
		log.Printf("comando %s annullato: %v", c.Azione, err)
		return
	}
	log.Printf("eseguo: %s", c.Azione)
	time.Sleep(a.sis.Ritardo)
	if err := a.sis.Esegui(c.Azione); err != nil {
		log.Printf("%s non riuscito: %v", c.Azione, err)
		a.mu.Lock()
		a.errore = c.Azione + " non riuscito (" + err.Error() + ")"
		a.mu.Unlock()
	}
}

// ---------- ricerca nella rete di casa ----------

func cerca(ctx context.Context) []string {
	c, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil
	}
	defer c.Close()
	dest := map[string]bool{"255.255.255.255": true}
	addrs, _ := net.InterfaceAddrs()
	for _, x := range addrs {
		if n, err := netip.ParsePrefix(x.String()); err == nil && n.Addr().Is4() && n.Addr().IsPrivate() {
			dest[wol.Broadcast(n).String()] = true
		}
	}
	for ip := range dest {
		c.WriteToUDP([]byte(p.Ricerca), &net.UDPAddr{IP: net.ParseIP(ip), Port: p.PortaPC})
	}
	c.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
	visti, out := map[string]bool{}, []string(nil)
	b := make([]byte, 256)
	for ctx.Err() == nil && len(out) < 5 {
		n, da, err := c.ReadFromUDP(b)
		if err != nil {
			break
		}
		var r p.Risposta
		if json.Unmarshal(b[:n], &r) != nil || r.V != 1 || r.Porta < 1 || r.Porta > 65535 {
			continue
		}
		if s := net.JoinHostPort(da.IP.String(), strconv.Itoa(r.Porta)); !visti[s] {
			visti[s] = true
			out = append(out, s)
		}
	}
	return out
}
