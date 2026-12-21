# Guida

[← Torna alla presentazione](../README.md)

## Uso di tutti i giorni
| Voglio… | Come |
|---|---|
| Aggiungere un telefono | App → icona del telefono in alto → **Aggiungi telefono** |
| Togliere un telefono perso | App su un altro telefono → icona del telefono → **Revoca** |
| Aggiungere un PC | Installa il programma sul PC e conferma il codice nell'app |
| Cambiare nome o indirizzo RustDesk | App → icona delle impostazioni sul PC |
| Collegare un telefono se ho perso l'unico che avevo | Sul PC: menu **Start → PC Remote Control → Mostra il QR** |

**RustDesk:** l'app usa da sola l'IP Tailscale del PC. Perché funzioni, in RustDesk sul PC deve essere attivo **Impostazioni → Sicurezza → Abilita accesso IP diretto**. In alternativa scrivi l'ID RustDesk nelle impostazioni del PC.

## Se qualcosa non va
| Problema | Soluzione |
|---|---|
| "Centralina non raggiungibile" | Attiva Tailscale sull'iPhone e controlla che il NAS sia acceso |
| Il PC non trova la centralina | PC e NAS devono essere sullo stesso router. Altrimenti scrivi l'indirizzo del NAS nella pagina del PC |
| **Accendi** non funziona | Nel BIOS attiva *Wake on LAN* (o *Power On by PCI-E*) e disattiva *ErP*. Il PC deve essere collegato via cavo |
| "Risponde in rete, ma il programma sul PC no" | Riavvia il PC o esegui di nuovo l'installer |
| "Spento o sospeso", ma il PC è acceso | Il programma sul PC è fermo e Windows blocca i controlli di rete: riavvia il PC |
| Nessun telefono e nessun PC collegato | Nel file Compose cambia `RIAPRI_CONFIGURAZIONE` da `"no"` a `"si"`, riavvia il progetto, collega il telefono dalla pagina del passo 2, poi rimetti `"no"` |
