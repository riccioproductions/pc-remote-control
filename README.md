<div align="center">

<img src="web/app/icon-180.png" alt="" width="96">

# PC Remote Control

**Telecomando self-hosted per PC Windows.** Accendi, spegni, riavvia e sospendi i tuoi PC dallo smartphone, anche da fuori casa, senza aprire porte sul router.

[![Backend](https://img.shields.io/badge/Backend-Go-00ADD8?logo=go&logoColor=white)](#tecnologie)
[![Frontend](https://img.shields.io/badge/Frontend-JavaScript-F7DF1E?logo=javascript&logoColor=black)](#tecnologie)
[![Windows](https://img.shields.io/badge/Installer-Inno%20Setup-264F9C)](#tecnologie)
[![Deploy](https://img.shields.io/badge/Deploy-Docker-2496ED?logo=docker&logoColor=white)](#installazione)
[![Rete](https://img.shields.io/badge/Rete-Tailscale-242424?logo=tailscale&logoColor=white)](#come-funziona)
[![App](https://img.shields.io/badge/App-PWA-5A0FC8?logo=pwa&logoColor=white)](#tecnologie)
[![Licenza](https://img.shields.io/badge/Licenza-MIT-green)](LICENSE)

<img src="docs/mockups/01-elenco.png" alt="Elenco dei PC" width="260">

</div>

> **In English:** self-hosted remote for Windows PCs. A Go container on your server, a small Windows service and a web app on your smartphone let you wake, shut down, restart and suspend your computers from anywhere over Tailscale, with no open router ports. The interface is in Italian.

## Funzionalità

- Accensione con Wake-on-LAN, spegnimento, riavvio e sospensione
- Stato reale di ogni PC, con verifica dell'esito dei comandi
- Accesso a RustDesk con un tocco
- Più PC e più smartphone, abbinati con QR e codice di 6 cifre
- Configurazione dal browser, con rilevamento automatico di IP e MAC

<table>
  <tr>
    <td align="center"><img src="docs/mockups/02-conferma.png" width="230" alt="Conferma di un comando"></td>
    <td align="center"><img src="docs/mockups/03-telefoni.png" width="230" alt="Smartphone autorizzati"></td>
    <td align="center"><img src="docs/mockups/04-impostazioni.png" width="230" alt="Impostazioni del PC"></td>
  </tr>
</table>

## Come funziona

```mermaid
flowchart LR
    T["Smartphone (PWA)"] -- "HTTPS via Tailscale" --> C["Centralina (Docker, server)"]
    P["Servizio Windows"] -- "TLS 1.3, rete di casa" --> C
    C -. "Wake-on-LAN" .-> P
```

La centralina riceve i comandi dallo smartphone e il servizio Windows li esegue. Nessuna porta aperta sul router o sul PC.

**Sicurezza:** una chiave per ogni dispositivo, richieste firmate con HMAC-SHA256 contro la ripetizione, limite ai tentativi, certificato verificato dai PC e container senza privilegi. Dettagli nell'[architettura](docs/ARCHITETTURA.md).

## Tecnologie

Go · HTML, CSS e JavaScript senza framework (PWA) · Tailscale incorporato (`tsnet`) · Inno Setup · Docker (amd64 e arm64) · GitHub Actions

## Installazione

Servono un server sempre acceso con Docker, un PC Windows 10 o 11 collegato via cavo, uno smartphone e un account Tailscale.

1. **Server:** avvia un progetto Docker Compose con il file [`compose.yaml`](compose.yaml).
2. **Tailscale:** dalla rete di casa apri `http://INDIRIZZO-DEL-SERVER:8787` e premi **Collega a Tailscale**.
3. **PC:** installa `PC-Remote-Control-Installer.exe` dall'[ultima versione](../../releases/latest) e conferma il codice di 6 cifre.
4. **Smartphone:** con Tailscale attivo inquadra il QR e aggiungi l'app alla schermata Home.

Tutti i passaggi e la soluzione dei problemi sono nella [guida](docs/GUIDA.md).

## Licenza

[MIT](LICENSE). Le licenze delle librerie incluse sono in [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt).
