// Package internal definisce i messaggi scambiati tra PC e centralina.
package internal

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
)

const (
	PortaPagina  = 8787 // pagina di configurazione (HTTP, solo rete di casa)
	PortaPC      = 8788 // collegamento dei PC (TLS) e ricerca automatica (UDP)
	Ricerca      = "TELECOMANDO-PC?1"
	Spegni       = "spegni"
	Riavvia      = "riavvia"
	Sospendi     = "sospendi"
	Accendi      = "accendi"
	InAttesa     = "attesa"
	Approvato    = "approvato"
	Rifiutato    = "rifiutato"
	AttesaMaxSec = 10 // durata massima di una richiesta "attendi"
)

type (
	Risposta struct { // risposta alla ricerca automatica
		V     int `json:"v"`
		Porta int `json:"porta"`
	}
	Inizio struct {
		Nome    string `json:"nome"`
		Impegno string `json:"impegno"` // SHA-256 del nonce del PC, rivelato solo dopo
	}
	Iniziato struct {
		ID    string `json:"id"`
		Nonce string `json:"nonce"`
	}
	Rivela struct {
		ID    string `json:"id"`
		Nonce string `json:"nonce"`
	}
	Esito struct {
		Stato  string `json:"stato"`
		PC     string `json:"pc,omitempty"`
		Chiave string `json:"chiave,omitempty"`
	}
	Presenza struct {
		MAC         []string `json:"mac"`
		IP          []string `json:"ip"`
		IPTailscale string   `json:"ip_tailscale"`
		Avvio       int64    `json:"avvio"` // ora di accensione di Windows (secondi UTC)
		Errore      string   `json:"errore"`
	}
	Comando struct {
		ID     string `json:"id,omitempty"`
		Azione string `json:"azione,omitempty"`
	}
	Invito struct {
		Codice string `json:"codice"`
		URL    string `json:"url"`
		QR     string `json:"qr"` // immagine PNG come data: URI
	}
)

func Impegno(nonce string) string {
	h := sha256.Sum256([]byte(nonce))
	return hex.EncodeToString(h[:])
}

// CodiceConferma è il numero mostrato sia sul PC sia nella centralina. Dipende dal certificato
// visto dal PC e da due numeri casuali: se qualcuno si mette in mezzo, i due codici sono diversi.
func CodiceConferma(impronta, noncePC, nonceHub string) string {
	h := sha256.Sum256([]byte("conferma:" + impronta + ":" + noncePC + ":" + nonceHub))
	n := binary.BigEndian.Uint64(h[:8]) % 1_000_000
	return fmt.Sprintf("%03d %03d", n/1000, n%1000)
}
