# Architettura

```
Smartphone (PWA) ──HTTPS ts.net, solo tailnet──▶ centralina (Docker, server) ◀──TLS 8788, LAN── servizio Windows
                                                   └── Magic Packet UDP ──▶ PC spenti
```

| Percorso | Ruolo |
|---|---|
| `cmd/centralina`, `internal/hub` | Centralina: API telefoni, canale dei PC, pagina iniziale, Wake-on-LAN |
| `internal/rete` | Tailscale incorporato (`tsnet`): accesso, certificato HTTPS, nome dei dispositivi |
| `cmd/telecomando-pc`, `internal/agente` | Servizio Windows e pannello locale (solo `127.0.0.1`, porta libera scelta a ogni avvio) |
| `internal/sicurezza` | Firma HMAC, anti-replay, limite di richieste |
| `web/app`, `web/casa` | PWA; pagina di configurazione e pannello |

## Porte del server (solo rete di casa)
- `8787/tcp`: configurazione iniziale, HTTP. Si chiude dopo il primo telefono.
- `8788/tcp`: PC, TLS 1.3. `8788/udp`: ricerca automatica.

L'app per i telefoni non è esposta sulla LAN: esiste solo dentro Tailscale. Sui PC non si apre nessuna porta.

## Sicurezza
- Ogni telefono e ogni PC ha una chiave da 256 bit. Firma: `METODO:PERCORSO:TIMESTAMP:NONCE:SHA256(corpo)`, tolleranza 30 s, nonce memorizzati, blocco di 5 minuti dopo 5 errori.
- Sul telefono la chiave è un `CryptoKey` non esportabile in IndexedDB.
- Abbinamento del PC: scambio con impegno crittografico e codice di 6 cifre che dipende dal certificato della centralina. Dopo, il PC accetta solo quel certificato.
- Abbinamento del telefono: codice casuale di 8 caratteri, usabile una volta entro 10 minuti; dopo 10 tentativi errati gli inviti decadono.
- Il PC esegue un comando solo se la centralina conferma che è ancora valido.
- Le chiavi sono in `/dati/centralina.json` (volume Docker) e in `C:\ProgramData\TelecomandoPC` (solo SYSTEM e Administrators). Mai nel repository.

- Le porte del server accettano solo IPv4 e solo indirizzi di casa o Tailscale. Al massimo 20 abbinamenti di PC ogni 10 minuti, compresi quelli falliti: il codice di 6 cifre non si può indovinare a tentativi.
- Su Windows il gettone del pannello cambia a ogni avvio e la cartella dei dati nasce già riservata agli amministratori.

Limiti noti:
- La pagina iniziale usa HTTP: va aperta da una rete di casa fidata, solo durante la configurazione. Appartiene al primo browser che la apre.
- Chi controlla il server controlla i comandi dei PC. Un PC abbinato può invitare telefoni.
- Il nome `telecomando.<tailnet>.ts.net` compare nei registri pubblici dei certificati.

## Dipendenze
- `tailscale.com`: HTTPS valido e accesso da fuori senza installare altro.
- `golang.org/x/sys`: servizio Windows. `skip2/go-qrcode`: QR, senza altre dipendenze.

## Sviluppo
```
go test ./internal/...
go run ./cmd/centralina -dati ./dist/dati -prova 127.0.0.1:8790     # senza Tailscale, solo locale
```
La GitHub Action esegue i test e costruisce installer e immagine. Un tag `v*` pubblica l'immagine su GHCR e crea la release con installer e `compose.yaml`.
