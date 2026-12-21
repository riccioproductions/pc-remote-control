'use strict';
const $ = (s) => document.querySelector(s);
const chiama = async (metodo, url, dati) => {
  const r = await fetch(url, { method: metodo, cache: 'no-store', body: dati && JSON.stringify(dati) });
  return { ok: r.ok, stato: r.status, dati: await r.json() };
};
const TESTI = {
  cerco: ['Cerco la centralina nella rete di casa…', 'Il NAS deve essere acceso e collegato allo stesso router. Se non la trova, scrivi il suo indirizzo.'],
  conferma: ['Confronta questo codice con quello mostrato dalla centralina (o dall’app sul telefono) e premi «Sì, collega».', 'Se i codici sono diversi, rifiuta.'],
  rifiutato: ['Collegamento rifiutato o scaduto.', ''],
  scollegato: ['Collegamento alla centralina in corso…', 'Se dura più di un minuto, controlla che il NAS sia acceso.'],
  collegato: ['✓ PC collegato alla centralina.', 'Puoi chiudere questa pagina: il programma continua a funzionare da solo.'],
  revocato: ['Questo PC è stato rimosso dalla centralina.', ''],
};
async function giro() {
  try {
    const r = await chiama('GET', '/stato');
    if (r.stato === 403) { $('#stato').textContent = 'Pagina scaduta: riaprila da «PC Remote Control» nel menu Start.'; return; }
    const [testo, dettaglio] = TESTI[r.dati.fase];
    $('#stato').textContent = testo;
    $('#stato').className = r.dati.fase === 'collegato' ? 'ok' : '';
    $('#dettaglio').textContent = dettaglio;
    $('#codice').textContent = r.dati.codice || '';
    $('#manuale').hidden = r.dati.fase !== 'cerco';
    $('#ricomincia').hidden = !['rifiutato', 'revocato'].includes(r.dati.fase);
    $('#telefono').hidden = r.dati.fase !== 'collegato';
    $('#errore').textContent = '';
  } catch { $('#errore').textContent = 'Il programma non risponde. Riprovo…'; }
}
$('#manuale').onsubmit = async (e) => {
  e.preventDefault();
  const r = await chiama('POST', '/indirizzo', { ip: $('#ip').value.trim() });
  $('#errore').textContent = r.ok ? '' : 'Indirizzo non valido: deve essere simile a 192.168.1.20.';
};
$('#ricomincia').onclick = async () => { await chiama('POST', '/ricomincia'); giro(); };
$('#invito').onclick = async () => {
  const r = await chiama('POST', '/invito');
  if (!r.ok) { $('#errore').textContent = 'QR non disponibile: completa prima il passo Tailscale sulla centralina.'; return; }
  $('#qr img').src = r.dati.qr;
  $('#qr .codice').textContent = r.dati.codice;
  $('#qr').hidden = false;
};
giro();
setInterval(giro, 2000);
