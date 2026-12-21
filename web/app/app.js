'use strict';

const $ = (s, r = document) => r.querySelector(s);
const pausa = (ms) => new Promise((r) => setTimeout(r, ms));
const NOMI = { acceso: 'Acceso', spento: 'Spento o sospeso', verifica: 'Controllo…',
  raggiungibile: 'Risponde in rete, ma il programma sul PC no', corso: 'Comando in corso…', ignoto: 'Stato sconosciuto' };
// esito(pc, iniziale, visto) dice se il cambiamento atteso è davvero avvenuto.
const AZIONI = {
  accendi: { limite: 240, fatto: 'PC acceso (verificato).', esito: (pc) => pc.stato === 'acceso' },
  spegni: { limite: 180, fatto: 'PC spento (verificato).', esito: (pc) => pc.stato === 'spento',
    chiedi: 'Le app con documenti non salvati potrebbero bloccare lo spegnimento.' },
  sospendi: { limite: 90, fatto: 'PC sospeso (verificato).', esito: (pc) => pc.stato === 'spento' },
  riavvia: { limite: 420, fatto: 'PC riavviato (verificato).',
    esito: (pc, prima) => pc.stato === 'acceso' && Math.abs(pc.avvio - prima.avvio) > 30,
    chiedi: 'Perderai il collegamento per qualche minuto.' },
};
const ERRORI = {
  pc_non_collegato: 'Il PC non è collegato alla centralina.',
  comando_in_corso: 'C’è già un comando in corso.',
  nessuna_conferma: 'Il PC non ha confermato il comando.',
  invio_fallito: 'La centralina non è riuscita a inviare il segnale di accensione.',
  troppi_tentativi: 'Troppi tentativi: riprova tra qualche minuto.',
  codice_non_valido: 'Codice sbagliato, scaduto o già usato. Crea un nuovo QR.',
  rustdesk_non_valido: 'ID o IP RustDesk non valido.',
  richiesta_scaduta: 'Richiesta scaduta: ricomincia dal PC.',
  orario: 'L’orario del telefono non è corretto.',
};
const testoErrore = (e) => ERRORI[e] || 'Operazione non riuscita. Riprova.';

// ---------- memoria: la chiave è salvata come non esportabile ----------
function archivio(modo, fn) {
  return new Promise((ok, no) => {
    const a = indexedDB.open('telecomando', 1);
    a.onupgradeneeded = () => a.result.createObjectStore('dati');
    a.onerror = () => no(a.error);
    a.onsuccess = () => {
      const t = a.result.transaction('dati', modo);
      const q = fn(t.objectStore('dati'));
      t.oncomplete = () => { a.result.close(); ok(q.result); };
      t.onerror = t.onabort = () => { a.result.close(); no(t.error); };
    };
  });
}
let io = null; // { id, chiave: CryptoKey }

// ---------- richieste firmate ----------
const enc = new TextEncoder();
const hex = (b) => [...new Uint8Array(b)].map((x) => x.toString(16).padStart(2, '0')).join('');
let scarto = 0; // differenza tra l'orologio della centralina e quello del telefono (ms)

class SenzaRete extends Error {}

async function chiama(metodo, percorso, dati, ripeti = true) {
  const corpo = dati ? JSON.stringify(dati) : '';
  const headers = corpo ? { 'Content-Type': 'application/json' } : {};
  if (io) {
    const ts = String(Math.floor((Date.now() + scarto) / 1000));
    const nonce = hex(crypto.getRandomValues(new Uint8Array(16)));
    const impronta = hex(await crypto.subtle.digest('SHA-256', enc.encode(corpo)));
    const firma = await crypto.subtle.sign('HMAC', io.chiave, enc.encode(`${metodo}:${percorso}:${ts}:${nonce}:${impronta}`));
    Object.assign(headers, { 'X-Device': io.id, 'X-Timestamp': ts, 'X-Nonce': nonce, 'X-Signature': hex(firma) });
  }
  let r, j = {};
  try {
    r = await fetch(percorso, { method: metodo, headers, body: corpo || undefined, cache: 'no-store',
      credentials: 'omit', signal: AbortSignal.timeout(20000) });
    j = await r.json();
  } catch { throw new SenzaRete(); }
  if (r.status === 401 && j.errore === 'orario' && ripeti) {
    scarto = Date.parse(r.headers.get('Date')) - Date.now();
    return chiama(metodo, percorso, dati, false);
  }
  if (r.status === 401 && j.errore === 'dispositivo_sconosciuto' && io) {
    io = null;
    await archivio('readwrite', (s) => s.delete('io'));
    mostraAbbina('Questo telefono non è più autorizzato. Per ricollegarlo serve un nuovo QR.');
  }
  return { ok: r.ok, errore: j.errore, dati: j };
}

// ---------- abbinamento ----------
const codiceURL = new URLSearchParams(location.search).get('p') || '';
const daHome = navigator.standalone === true || matchMedia('(display-mode: standalone)').matches;

async function abbina(codice) {
  const r = await chiama('POST', '/api/abbina', { codice });
  if (!r.ok) return testoErrore(r.errore);
  const grezza = Uint8Array.from(r.dati.chiave.match(/../g), (b) => parseInt(b, 16));
  const chiave = await crypto.subtle.importKey('raw', grezza, { name: 'HMAC', hash: 'SHA-256' }, false, ['sign']);
  io = { id: r.dati.id, chiave };
  await archivio('readwrite', (s) => s.put(io, 'io'));
  avvia();
  return '';
}
function mostraAbbina(errore = '') {
  $('#installa').hidden = true;
  $('#apriTelefoni').hidden = true;
  $('#abbina').hidden = false;
  $('#erroreCodice').textContent = errore;
  $('#elenco').replaceChildren();
  $('#attese').replaceChildren();
}
async function provaCodice(codice) {
  mostraAbbina();
  $('#codice').value = codice;
  try { $('#erroreCodice').textContent = await abbina(codice); }
  catch (e) {
    $('#erroreCodice').textContent = e instanceof SenzaRete
      ? 'Centralina non raggiungibile: controlla che Tailscale sia attivo.' : 'Impossibile salvare i dati su questo telefono.';
  }
}

// ---------- elenco dei PC ----------
let pcs = [];
const schede = new Map(); // id -> { el, occupato }

function disegna(stato) {
  pcs = stato.pc;
  avviso(stato.avviso);
  $('#attese').replaceChildren(...stato.attese.map((a) => {
    const el = $('#modelloAttesa').content.firstElementChild.cloneNode(true);
    $('h2', el).textContent = `«${a.nome}» vuole collegarsi`;
    $('.codice', el).textContent = a.codice;
    el.querySelectorAll('button').forEach((b) => b.addEventListener('click', async () => {
      el.querySelectorAll('button').forEach((x) => { x.disabled = true; });
      try {
        const r = await chiama('POST', `/api/attese/${a.id}/${b.dataset.scelta}`);
        if (!r.ok) avviso(testoErrore(r.errore));
      } catch { /* il prossimo aggiornamento mostra l'avviso di rete */ }
      aggiorna();
    }));
    return el;
  }));
  for (const [id, s] of schede) if (!pcs.some((p) => p.id === id)) { s.el.remove(); schede.delete(id); }
  for (const pc of pcs) {
    let s = schede.get(pc.id);
    if (!s) {
      s = { el: $('#modelloPC').content.firstElementChild.cloneNode(true), occupato: false };
      schede.set(pc.id, s);
      $('#elenco').append(s.el);
      s.el.querySelectorAll('[data-azione]').forEach((b) => b.addEventListener('click', () => esegui(pc.id, b.dataset.azione)));
      $('[data-fa]', s.el).addEventListener('click', () => impostazioni(pc.id));
    }
    aggiornaScheda(pc);
  }
  $('#vuoto')?.remove();
  if (!pcs.length && !stato.attese.length) {
    const p = document.createElement('p');
    p.id = 'vuoto';
    p.textContent = 'Nessun PC collegato. Installa il programma sul PC: la richiesta comparirà qui.';
    $('#elenco').append(p);
  }
}
function aggiornaScheda(pc, ignoto = false) {
  const s = schede.get(pc.id);
  const st = ignoto ? 'ignoto' : s.occupato ? 'corso' : pc.stato;
  $('h2', s.el).textContent = pc.nome;
  $('.stato', s.el).textContent = NOMI[st];
  $('.stato', s.el).dataset.s = st;
  s.el.querySelectorAll('[data-azione]').forEach((b) => {
    const accendi = b.dataset.azione === 'accendi';
    b.disabled = ignoto || s.occupato || (accendi ? pc.stato === 'acceso' || !pc.accendibile : pc.stato !== 'acceso');
  });
  const indirizzo = pc.rustdesk || pc.rustdesk_auto;
  $('.rustdesk', s.el).href = indirizzo ? `rustdesk://connection/new/${encodeURI(indirizzo)}` : 'rustdesk://';
}
const messaggio = (id, t) => { const s = schede.get(id); if (s) $('.messaggio', s.el).textContent = t; };
function avviso(t) { $('#avviso').textContent = t || ''; $('#avviso').hidden = !t; }

let inCorso = null;
function aggiorna() { // una sola richiesta alla volta; true se la centralina ha risposto
  inCorso ??= (async () => {
    try {
      const r = await chiama('GET', '/api/stato');
      if (r.ok) disegna(r.dati);
      else if (io) avviso(testoErrore(r.errore));
      return r.ok;
    } catch (e) {
      if (!(e instanceof SenzaRete)) throw e;
      avviso('Centralina non raggiungibile: controlla che Tailscale sia attivo sul telefono e che il NAS sia acceso.');
      pcs.forEach((pc) => aggiornaScheda(pc, true)); // senza rete non si finge che il PC sia spento
      return false;
    }
  })().finally(() => { inCorso = null; });
  return inCorso;
}

function conferma(titolo, testo, bottone) {
  return new Promise((ok) => {
    const d = $('#conferma');
    const [no, si] = d.querySelectorAll('button');
    $('h2', d).textContent = titolo;
    $('p', d).textContent = testo;
    si.textContent = bottone;
    d.returnValue = '';
    no.onclick = () => d.close('no');
    si.onclick = () => d.close('si');
    d.addEventListener('close', () => ok(d.returnValue === 'si'), { once: true });
    d.showModal();
  });
}

async function esegui(id, nome) {
  const az = AZIONI[nome];
  const s = schede.get(id);
  const prima = { ...pcs.find((p) => p.id === id) };
  const titolo = nome[0].toUpperCase() + nome.slice(1);
  if (az.chiedi && !(await conferma(`${titolo} «${prima.nome}»?`, az.chiedi, titolo))) return;
  if (s.occupato) return;
  s.occupato = true;
  aggiornaScheda(prima);
  messaggio(id, 'Invio del comando…');
  try {
    let certo = true;
    try {
      const r = await chiama('POST', `/api/pc/${id}/${nome}`, { conferma: true });
      if (!r.ok) { messaggio(id, testoErrore(r.errore)); return; }
    } catch (e) {
      if (!(e instanceof SenzaRete)) throw e;
      certo = false;
    }
    messaggio(id, certo ? 'Comando ricevuto. Attendo l’esito…' : 'Risposta non arrivata: controllo se il comando è partito…');
    const fine = Date.now() + (certo ? az.limite : 45) * 1000;
    while (Date.now() < fine) {
      await pausa(2000);
      const visto = await aggiorna();
      const pc = pcs.find((p) => p.id === id);
      if (!pc) return;
      if (!visto) continue;
      if (pc.errore && pc.stato === 'acceso') { messaggio(id, `Il PC segnala: ${pc.errore}`); return; }
      if (az.esito(pc, prima)) {
        messaggio(id, az.fatto);
        setTimeout(() => { if ($('.messaggio', s.el).textContent === az.fatto) messaggio(id, ''); }, 20000);
        return;
      }
    }
    messaggio(id, nome === 'accendi'
      ? 'Il PC non risulta acceso. Controlla il cavo di rete e l’opzione Wake-on-LAN nel BIOS.'
      : 'Esito non verificato: lo stato del PC non è cambiato come previsto.');
  } finally {
    s.occupato = false;
    const pc = pcs.find((p) => p.id === id);
    if (pc) aggiornaScheda(pc);
    aggiorna();
  }
}

// ---------- impostazioni di un PC ----------
let aperto = '';
function impostazioni(id) {
  const pc = pcs.find((p) => p.id === id);
  aperto = id;
  $('#nomePC').value = pc.nome;
  $('#rustdeskPC').value = pc.rustdesk;
  $('#rustdeskPC').placeholder = pc.rustdesk_auto || 'ID oppure IP';
  $('#aiutoRustdesk').textContent = pc.rustdesk_auto
    ? `Lascia vuoto per usare l’IP Tailscale rilevato: ${pc.rustdesk_auto}.`
    : 'IP Tailscale non rilevato: scrivi l’ID o l’IP mostrato da RustDesk sul PC.';
  $('#erroreImpostazioni').textContent = '';
  $('#impostazioni').showModal();
}
async function modifica(azione, dati) {
  try {
    const r = await chiama('POST', `/api/pc/${aperto}/${azione}`, dati);
    if (r.ok) { $('#impostazioni').close(); aggiorna(); } else $('#erroreImpostazioni').textContent = testoErrore(r.errore);
  } catch { $('#erroreImpostazioni').textContent = 'Centralina non raggiungibile.'; }
}
$('#chiudiImpostazioni').onclick = () => $('#impostazioni').close();
$('#salvaImpostazioni').onclick = () => modifica('modifica', { nome: $('#nomePC').value, rustdesk: $('#rustdeskPC').value });
$('#rimuoviPC').onclick = async () => {
  if (await conferma('Rimuovere il PC?', 'Non potrai più comandarlo finché non lo colleghi di nuovo.', 'Rimuovi')) {
    modifica('rimuovi', { conferma: true });
  }
};

// ---------- telefoni ----------
async function elencoTelefoni() {
  const r = await chiama('GET', '/api/telefoni');
  if (!r.ok) { $('#erroreTelefoni').textContent = testoErrore(r.errore); return; }
  $('#listaTelefoni').replaceChildren(...r.dati.telefoni.map((t) => {
    const li = document.createElement('li');
    const nome = document.createElement('span');
    nome.textContent = `${t.nome}${t.questo ? ' (questo)' : ''}, dal ${new Date(t.aggiunto * 1000).toLocaleDateString('it')}`;
    const b = document.createElement('button');
    b.className = 'btn';
    b.type = 'button';
    b.textContent = 'Revoca';
    b.onclick = async () => {
      const testo = t.questo ? 'È il telefono che stai usando: perderai subito l’accesso.' : 'Non potrà più comandare i PC.';
      if (!(await conferma(`Revocare «${t.nome}»?`, testo, 'Revoca'))) return;
      protetta(async () => {
        await chiama('POST', `/api/telefoni/${t.id}/revoca`);
        if (t.questo) { $('#telefoni').close(); await aggiorna(); } else await elencoTelefoni();
      });
    };
    li.append(nome, b);
    return li;
  }));
}
async function protetta(fn) {
  $('#erroreTelefoni').textContent = '';
  try { await fn(); } catch { $('#erroreTelefoni').textContent = 'Centralina non raggiungibile.'; }
}
$('#apriTelefoni').onclick = () => { $('#qr').hidden = true; $('#telefoni').showModal(); protetta(elencoTelefoni); };
$('#chiudiTelefoni').onclick = () => $('#telefoni').close();
$('#aggiungiTelefono').onclick = () => protetta(async () => {
  const r = await chiama('POST', '/api/invito');
  if (!r.ok) { $('#erroreTelefoni').textContent = testoErrore(r.errore); return; }
  $('#qr img').src = r.dati.qr;
  $('#qr .codice').textContent = r.dati.codice;
  $('#qr').hidden = false;
});

// ---------- avvio ----------
$('#formCodice').onsubmit = (e) => { e.preventDefault(); provaCodice($('#codice').value.trim()); };
$('#usaQui').onclick = () => provaCodice(codiceURL);
document.addEventListener('visibilitychange', () => { if (!document.hidden && io) aggiorna(); });

let ciclo = false;
async function avvia() {
  $('#abbina').hidden = $('#installa').hidden = true;
  $('#apriTelefoni').hidden = false;
  if ('serviceWorker' in navigator) navigator.serviceWorker.register('sw.js').catch(() => {});
  if (ciclo) { aggiorna(); return; }
  ciclo = true;
  while (io) {
    if (!document.hidden) await aggiorna();
    await pausa(5000);
  }
  ciclo = false;
}
(async () => {
  try { io = (await archivio('readonly', (s) => s.get('io'))) || null; } catch { io = null; }
  if (io) avvia();
  else if (codiceURL && !daHome) { $('#codiceVisto').textContent = codiceURL; $('#installa').hidden = false; }
  else if (codiceURL) provaCodice(codiceURL);
  else mostraAbbina();
})();
