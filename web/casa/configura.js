'use strict';
const $ = (s) => document.querySelector(s);
const chiama = async (metodo, url) => {
  const r = await fetch(url, { method: metodo, cache: 'no-store' });
  return { stato: r.status, dati: await r.json() };
};
const RETE = {
  avvio: ['Avvio del collegamento…'],
  accesso: ['Collega la centralina al tuo account Tailscale, lo stesso usato su PC e telefono.', 'Collega a Tailscale'],
  https: ['Collegata. Ora attiva HTTPS: nella pagina che si apre vai in fondo, alla voce «HTTPS Certificates», e premi «Enable HTTPS». Se «MagicDNS» è spento, attivalo prima.',
    'Apri le impostazioni Tailscale', 'https://login.tailscale.com/admin/dns'],
  certificato: ['Preparo il certificato HTTPS. Può richiedere un paio di minuti.'],
  pronta: ['Collegata e sicura.'],
};
function blocca(testo) {
  ['rete', 'pc', 'telefono'].forEach((i) => { $(`#${i}`).hidden = true; });
  $('#blocco').hidden = false;
  $('#blocco p').textContent = testo;
}
let ultime = '';
function attese(lista) {
  if (JSON.stringify(lista) === ultime) return; // non ridisegna i pulsanti mentre si stanno premendo
  ultime = JSON.stringify(lista);
  $('#attese').replaceChildren(...lista.map((a) => {
    const d = document.createElement('div');
    const t = document.createElement('p');
    t.textContent = `«${a.nome}» vuole collegarsi. Sul PC vedi lo stesso codice?`;
    const c = document.createElement('p');
    c.className = 'codice';
    c.textContent = a.codice;
    d.append(t, c);
    for (const [scelta, testo] of [['approva', 'Sì, collega'], ['rifiuta', 'No, rifiuta']]) {
      const b = document.createElement('button');
      b.type = 'button';
      b.textContent = testo;
      if (scelta === 'approva') b.className = 'primario';
      b.onclick = async () => { await chiama('POST', `/setup/attese/${a.id}/${scelta}`); giro(); };
      d.append(b);
    }
    return d;
  }));
}
async function giro() {
  try {
    const { stato, dati } = await chiama('GET', '/setup/stato');
    $('#errore').textContent = '';
    if (stato === 410) { clearInterval(timer); return blocca('Tutto pronto: la centralina è configurata. Da ora si gestisce dall’app sul telefono. Per collegare un altro telefono puoi anche usare «PC Remote Control» sul PC Windows.'); }
    if (stato === 423) return blocca('La configurazione è già aperta in un altro browser. Continua lì, oppure attendi 5 minuti dopo averlo chiuso.');
    if (stato !== 200) throw new Error();
    $('#blocco').hidden = true;
    ['rete', 'pc', 'telefono'].forEach((i) => { $(`#${i}`).hidden = false; });
    const [testo, bottone, link] = RETE[dati.rete.fase];
    const url = link || dati.rete.accesso;
    $('#testoRete').textContent = testo;
    $('#testoRete').className = dati.rete.fase === 'pronta' ? 'ok' : '';
    $('#linkRete').hidden = !(bottone && url);
    if (bottone && url) { $('#linkRete').textContent = bottone; $('#linkRete').href = url; }
    $('#invito').disabled = dati.rete.fase !== 'pronta';
    $('#fatti').textContent = dati.pc ? `Collegati: ${dati.pc.join(', ')}` : '';
    attese(dati.attese);
  } catch { $('#errore').textContent = 'La centralina non risponde. Riprovo…'; }
}
$('#invito').onclick = async () => {
  const { stato, dati } = await chiama('POST', '/setup/invito');
  if (stato !== 200) { $('#errore').textContent = 'QR non disponibile: completa prima il passo 1.'; return; }
  $('#qr img').src = dati.qr;
  $('#qr .codice').textContent = dati.codice;
  $('#qr').hidden = false;
};
const timer = setInterval(giro, 2000);
giro();
