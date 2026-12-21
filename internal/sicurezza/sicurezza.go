// Package sicurezza contiene firma HMAC-SHA256 anti-replay e limitatore di richieste.
//
// Messaggio firmato: "METODO:PERCORSO:TIMESTAMP:NONCE:SHA256_HEX(corpo)",
// con una chiave diversa per ogni telefono e per ogni PC.
package sicurezza

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"
)

const (
	Finestra  = 30 * time.Second // scarto massimo dell'orologio
	durataNon = 2 * Finestra     // memoria dei nonce: copre l'intera finestra di validità
	HDevice   = "X-Device"       // identificativo di telefono o PC
	HTime     = "X-Timestamp"    // secondi UTC
	HNonce    = "X-Nonce"        // 16 byte esadecimali
	HFirma    = "X-Signature"    // HMAC esadecimale
)

var (
	ErrFormato = errors.New("intestazioni di firma mancanti o non valide")
	ErrOrario  = errors.New("orario fuori finestra")
	ErrFirma   = errors.New("firma errata")
	ErrReplay  = errors.New("richiesta ripetuta")

	reTS    = regexp.MustCompile(`^[0-9]{1,12}$`)
	reNonce = regexp.MustCompile(`^[0-9a-f]{32}$`)
	reFirma = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Casuale restituisce n byte casuali in esadecimale.
func Casuale(n int) string {
	b := make([]byte, n)
	rand.Read(b) // non fallisce mai (crypto/rand termina il processo in caso di errore)
	return hex.EncodeToString(b)
}

// Codice restituisce un codice leggibile, senza caratteri ambigui (0/O, 1/I/L).
func Codice(n int) string {
	const alfabeto = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	out := make([]byte, 0, n)
	buf := make([]byte, 1)
	for len(out) < n {
		rand.Read(buf)
		if int(buf[0]) < 256/len(alfabeto)*len(alfabeto) { // niente distorsione da modulo
			out = append(out, alfabeto[int(buf[0])%len(alfabeto)])
		}
	}
	return string(out)
}

func Uguali(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func firma(chiave []byte, metodo, percorso, ts, nonce string, corpo []byte) string {
	h := sha256.Sum256(corpo)
	m := hmac.New(sha256.New, chiave)
	m.Write([]byte(metodo + ":" + percorso + ":" + ts + ":" + nonce + ":" + hex.EncodeToString(h[:])))
	return hex.EncodeToString(m.Sum(nil))
}

// Firma aggiunge le intestazioni a una richiesta in uscita.
func Firma(r *http.Request, id string, chiave []byte, corpo []byte, adesso time.Time) {
	ts, nonce := strconv.FormatInt(adesso.Unix(), 10), Casuale(16)
	r.Header.Set(HDevice, id)
	r.Header.Set(HTime, ts)
	r.Header.Set(HNonce, nonce)
	r.Header.Set(HFirma, firma(chiave, r.Method, r.URL.Path, ts, nonce, corpo))
}

// Verificatore controlla le firme e ricorda i nonce già usati.
type Verificatore struct {
	Adesso func() time.Time
	mu     sync.Mutex
	nonce  map[string]time.Time
}

func NuovoVerificatore() *Verificatore {
	return &Verificatore{Adesso: time.Now, nonce: map[string]time.Time{}}
}

func (v *Verificatore) Verifica(r *http.Request, id string, chiave, corpo []byte) error {
	ts, nonce, f := r.Header.Get(HTime), r.Header.Get(HNonce), r.Header.Get(HFirma)
	if len(chiave) < 32 || !reTS.MatchString(ts) || !reNonce.MatchString(nonce) || !reFirma.MatchString(f) {
		return ErrFormato
	}
	// La firma si controlla prima dell'orario: "orario errato" viene detto solo a chi ha la chiave.
	if !Uguali(f, firma(chiave, r.Method, r.URL.Path, ts, nonce, corpo)) {
		return ErrFirma
	}
	sec, _ := strconv.ParseInt(ts, 10, 64)
	adesso := v.Adesso()
	if d := adesso.Sub(time.Unix(sec, 0)); d > Finestra || d < -Finestra {
		return ErrOrario
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for k, t := range v.nonce {
		if adesso.Sub(t) > durataNon+time.Second {
			delete(v.nonce, k)
		}
	}
	k := id + ":" + nonce
	if _, visto := v.nonce[k]; visto {
		return ErrReplay
	}
	v.nonce[k] = adesso
	return nil
}

// Limitatore: massimo di richieste al minuto e blocco dopo troppi errori, per indirizzo.
type Limitatore struct {
	Adesso      func() time.Time
	MaxAlMinuto int
	MaxErrori   int
	Blocco      time.Duration
	mu          sync.Mutex
	voci        map[string]*voce
}

type voce struct {
	inizio        time.Time
	richieste     int
	errori        int
	ultimoErrore  time.Time
	bloccatoFinoA time.Time
}

func NuovoLimitatore(maxAlMinuto int) *Limitatore {
	return &Limitatore{Adesso: time.Now, MaxAlMinuto: maxAlMinuto, MaxErrori: 5,
		Blocco: 5 * time.Minute, voci: map[string]*voce{}}
}

func (l *Limitatore) Permesso(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	ora := l.Adesso()
	v := l.voci[ip]
	if v == nil {
		for k, x := range l.voci { // pulizia: la memoria non cresce senza limite
			if ora.Sub(x.inizio) > l.Blocco && ora.After(x.bloccatoFinoA) {
				delete(l.voci, k)
			}
		}
		v = &voce{inizio: ora}
		l.voci[ip] = v
	}
	if ora.Before(v.bloccatoFinoA) {
		return false
	}
	if ora.Sub(v.inizio) >= time.Minute {
		v.inizio, v.richieste = ora, 0
	}
	v.richieste++
	return v.richieste <= l.MaxAlMinuto
}

func (l *Limitatore) Errore(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ora := l.Adesso()
	v := l.voci[ip]
	if v == nil {
		v = &voce{inizio: ora}
		l.voci[ip] = v
	}
	if ora.Sub(v.ultimoErrore) > l.Blocco {
		v.errori = 0
	}
	v.errori++
	v.ultimoErrore = ora
	if v.errori >= l.MaxErrori {
		v.errori, v.bloccatoFinoA = 0, ora.Add(l.Blocco)
	}
}

func (l *Limitatore) Successo(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if v := l.voci[ip]; v != nil {
		v.errori = 0
	}
}
