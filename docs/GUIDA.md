# Guida

[← Torna alla presentazione](../README.md)

## Installazione

### 1. Avvia la centralina sul server
1. Apri la pagina da cui gestisci Docker sul server e crea un nuovo progetto **Compose**. In Portainer: **Stacks → Add stack**.
2. Come nome scrivi `pc-remote-control` e incolla tutto il contenuto del file [`compose.yaml`](../compose.yaml). Non devi modificare nulla.
3. Salva e avvia (**Up** o **Deploy**).

### 2. Collega la centralina a Tailscale
1. Da un computer della rete di casa apri `http://INDIRIZZO-DEL-SERVER:8787`, per esempio `http://192.168.1.20:8787`.
2. Premi **Collega a Tailscale** e accedi con il tuo account.
3. Se la pagina ti chiede di attivare HTTPS, premi il pulsante, vai in fondo alla pagina che si apre e premi **Enable HTTPS**. Si fa una volta sola.
4. Aspetta la scritta verde **Collegata e sicura**.
5. Consigliato: nel pannello Tailscale, sulla riga **telecomando**, apri il menu **⋯** e scegli **Disable key expiry**. Così non dovrai rifare l'accesso ogni 6 mesi.

Lascia aperta questa pagina.

### 3. Installa il programma sul PC
1. Scarica `PC-Remote-Control-Installer.exe` dall'[ultima versione](../../../releases/latest) e fai doppio clic.
2. Windows può avvisarti che l'editore è sconosciuto, perché il programma non ha una firma a pagamento. Premi **Ulteriori informazioni → Esegui comunque**.
3. Premi **Avanti** fino alla fine. Si apre una pagina con un codice di 6 cifre.
4. Nella pagina della centralina compare il tuo PC. Se il codice è lo stesso, premi **Sì, collega**.

Ripeti su ogni PC.

### 4. Collega lo smartphone
1. Installa l'app **Tailscale**, accedi con lo stesso account e attivala.
2. Nella pagina della centralina premi **Mostra il QR** e inquadralo con la fotocamera.
3. Aggiungi la pagina alla schermata Home: in Safari **Condividi → Aggiungi alla schermata Home**, in Chrome **⋮ → Aggiungi a schermata Home**.
4. Apri **Telecomando** dalla schermata Home. Se chiede un codice, scrivi quello mostrato sotto il QR.

## Uso di tutti i giorni
| Voglio… | Come |
|---|---|
| Aggiungere uno smartphone | App → icona del telefono in alto → **Aggiungi telefono** |
| Togliere uno smartphone perso | App su un altro smartphone → icona del telefono → **Revoca** |
| Aggiungere un PC | Installa il programma sul PC e conferma il codice nell'app |
| Cambiare nome o indirizzo RustDesk | App → icona delle impostazioni sul PC |
| Collegare uno smartphone se ho perso l'unico che avevo | Sul PC: menu **Start → PC Remote Control → Mostra il QR** |

**RustDesk:** l'app usa da sola l'IP Tailscale del PC. Perché funzioni, in RustDesk sul PC deve essere attivo **Impostazioni → Sicurezza → Abilita accesso IP diretto**. In alternativa scrivi l'ID RustDesk nelle impostazioni del PC.

## Se qualcosa non va
| Problema | Soluzione |
|---|---|
| "Centralina non raggiungibile" | Attiva Tailscale sullo smartphone e controlla che il server sia acceso |
| Il PC non trova la centralina | PC e server devono essere sullo stesso router. Altrimenti scrivi l'indirizzo del server nella pagina del PC |
| **Accendi** non funziona | Nel BIOS attiva *Wake on LAN* (o *Power On by PCI-E*) e disattiva *ErP*. Il PC deve essere collegato via cavo |
| "Risponde in rete, ma il programma sul PC no" | Riavvia il PC o esegui di nuovo l'installer |
| "Spento o sospeso", ma il PC è acceso | Il programma sul PC è fermo e Windows blocca i controlli di rete: riavvia il PC |
| Nessuno smartphone e nessun PC collegato | Nel file Compose cambia `RIAPRI_CONFIGURAZIONE` da `"no"` a `"si"`, riavvia il progetto, collega lo smartphone dalla pagina del passo 2, poi rimetti `"no"` |
