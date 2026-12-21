<div align="center">

<img src="web/app/icon-180.png" alt="" width="96">

# PC Remote Control

**Telecomando self-hosted per PC Windows.** Accendi, spegni, riavvia e sospendi i tuoi PC dall'iPhone, anche da fuori casa, senza aprire porte sul router.

[![Backend](https://img.shields.io/badge/Backend-Go-00ADD8?logo=go&logoColor=white)](#tecnologie)
[![Frontend](https://img.shields.io/badge/Frontend-JavaScript-F7DF1E?logo=javascript&logoColor=black)](#tecnologie)
[![Windows](https://img.shields.io/badge/Installer-Inno%20Setup-264F9C)](#tecnologie)
[![Deploy](https://img.shields.io/badge/Deploy-Docker-2496ED?logo=docker&logoColor=white)](#installazione)
[![Rete](https://img.shields.io/badge/Rete-Tailscale-242424?logo=tailscale&logoColor=white)](#sicurezza)
[![PWA](https://img.shields.io/badge/PWA-iOS-5A0FC8?logo=pwa&logoColor=white)](#installazione)
[![Licenza](https://img.shields.io/badge/Licenza-MIT-green)](LICENSE)

<img src="docs/mockups/01-elenco.png" alt="Elenco dei PC" width="260">

</div>

> **In English:** self-hosted remote for Windows PCs. A single Go container on your NAS, a small Windows service and an iPhone web app let you wake, shut down, restart and suspend your computers from anywhere over Tailscale, with no open router ports. The interface is in Italian.

---

## Indice

- [Funzionalità](#funzionalità)
- [Mockup](#mockup)
- [Come funziona](#come-funziona)
- [Sicurezza](#sicurezza)
- [Tecnologie](#tecnologie)
- [Installazione](#installazione)
- [Guida e sviluppo](#guida-e-sviluppo)
- [Licenza](#licenza)

---

## Funzionalità

- Accendere i PC con Wake-on-LAN, spegnerli, riavviarli e sospenderli
- Vedere lo stato reale: l'esito di ogni comando viene verificato
- Aprire RustDesk già indirizzato al PC scelto
- Gestire più PC e più telefoni, con revoca immediata
- Abbinare i telefoni con un QR e i PC con un codice di 6 cifre
- Configurare tutto dal browser: indirizzi IP e MAC vengono rilevati da soli

## Mockup

<table>
  <tr>
    <td align="center"><img src="docs/mockups/02-conferma.png" width="230" alt="Conferma di un comando"><br><sub><b>Conferma</b></sub></td>
    <td align="center"><img src="docs/mockups/03-telefoni.png" width="230" alt="Telefoni autorizzati"><br><sub><b>Telefoni</b></sub></td>
    <td align="center"><img src="docs/mockups/04-impostazioni.png" width="230" alt="Impostazioni del PC"><br><sub><b>Impostazioni</b></sub></td>
  </tr>
</table>

<details>
<summary>Configurazione iniziale dal browser</summary>

<img src="docs/mockups/05-configurazione.png" width="480" alt="Pagina di configurazione">

</details>

## Come funziona

```mermaid
flowchart LR
    T["iPhone (PWA)"] -- "HTTPS via Tailscale" --> C["Centralina (Docker, NAS)"]
    P["Servizio Windows"] -- "TLS 1.3, rete di casa" --> C
    C -. "Wake-on-LAN" .-> P
```

La centralina riceve i comandi dal telefono. Il servizio Windows si collega alla centralina e li esegue: sul PC non serve aprire nessuna porta.

## Sicurezza

- Nessuna porta aperta sul router e nessun servizio cloud oltre a Tailscale
- Una chiave da 256 bit per ogni dispositivo, generata all'abbinamento
- Richieste firmate con HMAC-SHA256, con protezione dalla ripetizione e limite ai tentativi
- Certificato della centralina verificato dai PC a ogni collegamento
- Container senza privilegi, con file system in sola lettura

Dettagli e limiti noti: [architettura](docs/ARCHITETTURA.md).

## Tecnologie

- Backend e servizio Windows: Go
- Frontend: HTML, CSS e JavaScript senza framework, come PWA
- Rete: Tailscale incorporato (`tsnet`)
- Installer: Inno Setup
- Deploy: Docker, per amd64 e arm64
- Costruzione e test: GitHub Actions

## Installazione

Servono un NAS sempre acceso con Docker, un PC Windows 10 o 11 collegato via cavo, un iPhone e un account Tailscale.

### 1. Avvia la centralina sul NAS
1. Apri la pagina del NAS da cui gestisci Docker e scegli di creare un nuovo progetto **Compose**. In Portainer: **Stacks → Add stack**.
2. Come nome scrivi `pc-remote-control` e incolla tutto il contenuto del file [`compose.yaml`](compose.yaml). Non devi modificare nulla.
3. Salva e avvia (**Up** o **Deploy**).

### 2. Collega la centralina a Tailscale
1. Dal computer di casa apri `http://INDIRIZZO-DEL-NAS:8787`. L'indirizzo è lo stesso che usi per gestire il NAS, per esempio `http://192.168.1.20:8787`.
2. Premi **Collega a Tailscale** e accedi con il tuo solito account.
3. Se la pagina ti chiede di attivare HTTPS, premi il pulsante, vai in fondo alla pagina che si apre e premi **Enable HTTPS**. Si fa una volta sola.
4. Aspetta la scritta verde **Collegata e sicura**.
5. Consigliato: nel pannello Tailscale, sulla riga **telecomando**, apri il menu **⋯** e scegli **Disable key expiry**. Così non dovrai rifare l'accesso ogni 6 mesi.

Lascia aperta questa pagina.

### 3. Installa il programma sul PC
1. Scarica `PC-Remote-Control-Installer.exe` dall'[ultima versione](../../releases/latest) e fai doppio clic.
2. Windows può avvisarti che l'editore è sconosciuto, perché il programma non ha una firma a pagamento. Premi **Ulteriori informazioni → Esegui comunque**.
3. Premi **Avanti** fino alla fine. Si apre una pagina con un codice di 6 cifre.
4. Nella pagina della centralina compare il tuo PC. Se il codice è lo stesso, premi **Sì, collega**.

Ripeti su ogni PC.

### 4. Collega l'iPhone
1. Installa **Tailscale** dall'App Store, accedi con lo stesso account e attivalo.
2. Nella pagina della centralina premi **Mostra il QR** e inquadralo con la fotocamera dell'iPhone.
3. In Safari tocca **Condividi → Aggiungi alla schermata Home → Aggiungi**.
4. Apri **Telecomando** dalla schermata Home. Se chiede un codice, scrivi quello mostrato sotto il QR.

## Guida e sviluppo

- [Uso quotidiano e soluzione dei problemi](docs/GUIDA.md)
- [Architettura, sicurezza e costruzione](docs/ARCHITETTURA.md)

## Licenza

Distribuito con licenza [MIT](LICENSE). Le librerie incluse e le loro licenze sono elencate in [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt).
