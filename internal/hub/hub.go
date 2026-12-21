// Package hub è la centralina: riceve i comandi dai telefoni e li passa ai PC.
package hub

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	p "pcremote/internal"
	"pcremote/internal/archivio"
	"pcremote/internal/sicurezza"
	"pcremote/internal/wol"
)

const (
	durataInvito = 10 * time.Minute
	tolleranza   = 6 * time.Second // dopo l'ultimo contatto, il PC è considerato scollegato
	maxCorpo     = 4096
	maxAttese    = 20 // abbinamenti di PC iniziati negli ultimi 10 minuti
)

type PC struct {
	ID, Nome, Chiave string
	MAC, IP          []string
	IPTailscale      string
	RustDesk         string // vuoto = usa l'IP Tailscale rilevato
	Aggiunto         time.Time
}

type Telefono struct {
	ID, Nome, Chiave string
	Aggiunto         time.Time
}

type Dati struct {
	Configurata bool // true dopo il primo telefono: la pagina di configurazione si chiude
	PC          []PC
	Telefoni    []Telefono
	Certificato string
	ChiaveTLS   string
}

// Rete descrive lo stato di Tailscale (implementata in package rete; finta nei test).
type Rete interface {
	Stato() StatoRete
	Chi(ctx context.Context, addr string) string // nome Tailscale del dispositivo, se noto
}

type StatoRete struct {
	Fase     string     `json:"fase"` // avvio | accesso | https | pronta
	Accesso  string     `json:"accesso,omitempty"`
	URL      string     `json:"url,omitempty"`
	Scadenza *time.Time `json:"scadenza,omitempty"`
}

type linea struct { // stato in memoria di un PC
	aperte        int
	visto         time.Time
	avvio         int64
	errore        string
	raggiungibile bool
	sondato       time.Time // ultimo controllo di rete mentre era scollegato
	occupata      bool
	comandi       chan p.Comando
}

type attesa struct {
	id, nome, impegno, noncePC, nonceHub, codice, stato string
	pc, chiave                                          string
	nata                                                time.Time
}

type Hub struct {
	Riapri  bool // riapre la pagina di configurazione (telefono perso), fino al prossimo abbinamento
	Sveglia func(mac, ip []string) error
	Sonda   func(ip string, mac []string) bool

	dati      *archivio.File[Dati]
	rete      Rete
	verifica  *sicurezza.Verificatore
	limTel    *sicurezza.Limitatore
	limPC     *sicurezza.Limitatore
	limPagina *sicurezza.Limitatore
	impronta  string
	cert      tls.Certificate

	mu        sync.Mutex
	linee     map[string]*linea
	conferme  map[string]chan struct{}
	attese    map[string]*attesa
	inviti    map[string]time.Time
	errInviti int
	guardato  time.Time // ultima volta che un telefono ha chiesto lo stato
	padrone   string    // sessione che sta usando la pagina di configurazione
	padroneT  time.Time
}

func Nuovo(percorso string, rete Rete) (*Hub, error) {
	d, err := archivio.Apri[Dati](percorso)
	if err != nil {
		return nil, err
	}
	h := &Hub{dati: d, rete: rete, Sveglia: wol.Invia, Sonda: sonda,
		verifica: sicurezza.NuovoVerificatore(), limTel: sicurezza.NuovoLimitatore(240),
		limPC: sicurezza.NuovoLimitatore(240), limPagina: sicurezza.NuovoLimitatore(240),
		linee: map[string]*linea{}, conferme: map[string]chan struct{}{},
		attese: map[string]*attesa{}, inviti: map[string]time.Time{}}
	return h, h.preparaCertificato()
}

// preparaCertificato crea al primo avvio il certificato usato solo tra PC e centralina.
// I PC ne memorizzano l'impronta durante l'abbinamento: non serve alcuna autorità.
func (h *Hub) preparaCertificato() error {
	var c, k string
	h.dati.Leggi(func(d *Dati) { c, k = d.Certificato, d.ChiaveTLS })
	if c == "" {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}
		t := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()),
			Subject: pkix.Name{CommonName: "centralina"}, DNSNames: []string{"centralina"},
			NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(50, 0, 0)}
		der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
		if err != nil {
			return err
		}
		kb, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return err
		}
		c = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
		k = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb}))
		if err := h.dati.Modifica(func(d *Dati) error { d.Certificato, d.ChiaveTLS = c, k; return nil }); err != nil {
			return err
		}
	}
	cert, err := tls.X509KeyPair([]byte(c), []byte(k))
	if err != nil {
		return err
	}
	s := sha256.Sum256(cert.Certificate[0])
	h.cert, h.impronta = cert, hex.EncodeToString(s[:])
	return nil
}

func (h *Hub) TLS() *tls.Config {
	return &tls.Config{Certificates: []tls.Certificate{h.cert}, MinVersion: tls.VersionTLS13}
}

// ---------- utilità HTTP ----------

type oggetto = map[string]any

func rispondi(w http.ResponseWriter, codice int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(codice)
	json.NewEncoder(w).Encode(v)
}

func errore(w http.ResponseWriter, codice int, testo string) {
	rispondi(w, codice, oggetto{"errore": testo})
}

func indirizzo(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

// protetto applica a ogni risposta limite di richieste e intestazioni di sicurezza.
func protetto(l *sicurezza.Limitatore, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := w.Header()
		s.Set("X-Content-Type-Options", "nosniff")
		s.Set("Referrer-Policy", "no-referrer")
		s.Set("Cache-Control", "no-store")
		s.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; "+
			"img-src 'self' data:; connect-src 'self'; manifest-src 'self'; base-uri 'none'; "+
			"form-action 'none'; frame-ancestors 'none'")
		if !l.Permesso(indirizzo(r)) {
			errore(w, http.StatusTooManyRequests, "troppi_tentativi")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func corpo(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCorpo))
	if err != nil {
		errore(w, http.StatusRequestEntityTooLarge, "richiesta_troppo_grande")
		return nil, false
	}
	return b, true
}

func leggi(w http.ResponseWriter, r *http.Request, v any) bool {
	b, ok := corpo(w, r)
	return ok && decodifica(w, b, v)
}

func decodifica(w http.ResponseWriter, b []byte, v any) bool {
	if json.Unmarshal(b, v) != nil {
		errore(w, http.StatusBadRequest, "richiesta_non_valida")
		return false
	}
	return true
}

var reteTailscale = netip.MustParsePrefix("100.64.0.0/10")

// soloCasa rifiuta chi arriva da Internet, anche se il router o l'IPv6 lasciano passare la connessione.
func soloCasa(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, err := netip.ParseAddr(indirizzo(r))
		a = a.Unmap()
		if err != nil || !(a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || reteTailscale.Contains(a)) {
			errore(w, http.StatusForbidden, "solo_rete_di_casa")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type gestore func(w http.ResponseWriter, r *http.Request, id string, corpo []byte)

// firmato accetta solo richieste firmate da un dispositivo noto. Il motivo preciso va nel log.
func (h *Hub) firmato(l *sicurezza.Limitatore, chiave func(id string) (string, bool), g gestore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, ok := corpo(w, r)
		if !ok {
			return
		}
		ip, id := indirizzo(r), r.Header.Get(sicurezza.HDevice)
		ch, noto := chiave(id)
		if !noto {
			l.Errore(ip)
			log.Printf("rifiutato %s su %q: dispositivo sconosciuto o revocato", ip, r.URL.Path)
			errore(w, http.StatusUnauthorized, "dispositivo_sconosciuto")
			return
		}
		k, _ := hex.DecodeString(ch)
		if err := h.verifica.Verifica(r, id, k, b); err != nil {
			log.Printf("rifiutato %s su %q: %v", ip, r.URL.Path, err)
			if errors.Is(err, sicurezza.ErrOrario) { // la firma è giusta: il client si corregge e riprova
				errore(w, http.StatusUnauthorized, "orario")
				return
			}
			l.Errore(ip)
			errore(w, http.StatusUnauthorized, "firma_rifiutata")
			return
		}
		l.Successo(ip)
		g(w, r, id, b)
	}
}

func (h *Hub) chiaveTelefono(id string) (c string, ok bool) {
	h.dati.Leggi(func(d *Dati) {
		for _, t := range d.Telefoni {
			if t.ID == id {
				c, ok = t.Chiave, true
			}
		}
	})
	return
}

func (h *Hub) pc(id string) (pc PC, ok bool) {
	h.dati.Leggi(func(d *Dati) {
		for _, x := range d.PC {
			if x.ID == id {
				pc, ok = x, true
				pc.MAC, pc.IP = slices.Clone(x.MAC), slices.Clone(x.IP)
			}
		}
	})
	return
}

func (h *Hub) chiavePC(id string) (string, bool) { x, ok := h.pc(id); return x.Chiave, ok }

func nomePulito(s, riserva string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	if s == "" {
		return riserva
	}
	return s
}

// ---------- inviti per i telefoni ----------

func (h *Hub) nuovoInvito() (p.Invito, error) {
	st := h.rete.Stato()
	if st.Fase != "pronta" {
		return p.Invito{}, errors.New("tailscale_non_pronto")
	}
	codice := sicurezza.Codice(8)
	u := st.URL + "/?p=" + codice
	png, err := qrcode.Encode(u, qrcode.Medium, 480)
	if err != nil {
		return p.Invito{}, err
	}
	h.mu.Lock()
	for c, t := range h.inviti {
		if time.Since(t) > durataInvito {
			delete(h.inviti, c)
		}
	}
	h.inviti[codice], h.errInviti = time.Now(), 0
	h.mu.Unlock()
	return p.Invito{Codice: codice, URL: u, QR: "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)}, nil
}

func (h *Hub) invito(w http.ResponseWriter) {
	i, err := h.nuovoInvito()
	if err != nil {
		errore(w, http.StatusConflict, err.Error())
		return
	}
	rispondi(w, 200, i)
}

func (h *Hub) usaInvito(codice string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, ok := h.inviti[codice]
	if !ok || time.Since(t) > durataInvito {
		if h.errInviti++; h.errInviti >= 10 { // qualcuno tira a indovinare: annulla tutto
			clear(h.inviti)
		}
		return false
	}
	delete(h.inviti, codice)
	return true
}

func (h *Hub) abbinaTelefono(w http.ResponseWriter, r *http.Request) {
	var in struct{ Codice string }
	if !leggi(w, r, &in) {
		return
	}
	codice := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(in.Codice))
	if !h.usaInvito(codice) {
		h.limTel.Errore(indirizzo(r))
		errore(w, http.StatusForbidden, "codice_non_valido")
		return
	}
	t := Telefono{ID: sicurezza.Casuale(8), Chiave: sicurezza.Casuale(32), Aggiunto: time.Now(),
		Nome: nomePulito(h.rete.Chi(r.Context(), r.RemoteAddr), "Telefono")}
	if err := h.dati.Modifica(func(d *Dati) error {
		d.Telefoni, d.Configurata = append(d.Telefoni, t), true
		return nil
	}); err != nil {
		log.Printf("salvataggio fallito: %v", err)
		errore(w, http.StatusInternalServerError, "salvataggio_fallito")
		return
	}
	h.mu.Lock()
	h.Riapri = false
	h.mu.Unlock()
	log.Printf("telefono abbinato: %q (%s)", t.Nome, t.ID)
	rispondi(w, 200, oggetto{"id": t.ID, "chiave": t.Chiave})
}
