// Programma Windows: un servizio in background più la pagina locale per l'abbinamento.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	p "pcremote/internal"
	"pcremote/internal/agente"
	"pcremote/internal/sicurezza"
)

const servizio = "TelecomandoPC"

var (
	// Percorsi chiesti a Windows, non alle variabili d'ambiente: quelle le può cambiare qualsiasi programma.
	cartella = filepath.Join(certo(windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)), "TelecomandoPC")
	sistema  = certo(windows.GetSystemDirectory())
)

func certo(s string, err error) string {
	if err != nil {
		panic(err)
	}
	return s
}

func main() {
	if ok, _ := svc.IsWindowsService(); ok {
		if err := svc.Run(servizio, gestore{}); err != nil {
			os.Exit(1)
		}
		return
	}
	cosa := "pannello"
	if len(os.Args) > 1 {
		cosa = os.Args[1]
	}
	fn, ok := map[string]func() error{"installa": installa, "ferma": ferma, "rimuovi": rimuovi,
		"rimuovi-vecchia": rimuoviVecchia, "avvio-rapido-no": avvioRapidoNo, "pannello": pannello, "pannello-admin": pannelloAdmin}[cosa]
	if !ok {
		os.Exit(2)
	}
	if err := fn(); err != nil {
		if strings.HasPrefix(cosa, "pannello") {
			avvisa("PC Remote Control", err.Error())
		}
		annota(cosa + ": " + err.Error())
		os.Exit(1)
	}
}

func annota(s string) {
	if f, err := os.OpenFile(filepath.Join(cartella, "installazione.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintln(f, time.Now().Format(time.DateTime), s)
		f.Close()
	}
}

func avvisa(titolo, testo string) {
	t, _ := windows.UTF16PtrFromString(testo)
	c, _ := windows.UTF16PtrFromString(titolo)
	windows.MessageBox(0, t, c, windows.MB_ICONWARNING)
}

func esegui(nome string, arg ...string) error {
	c := exec.Command(filepath.Join(sistema, nome), arg...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", nome, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func powershell(s string) error {
	return esegui(`WindowsPowerShell\v1.0\powershell.exe`, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", s)
}

// ---------- servizio ----------

type gestore struct{}

func (gestore) Execute(_ []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	s <- svc.Status{State: svc.StartPending}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	fine := make(chan error, 1)
	go func() { fine <- lavora(ctx) }()
	s <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case err := <-fine:
			log.Printf("terminato: %v", err)
			return true, 1 // Windows lo riavvia (azioni di ripristino)
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				s <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				s <- svc.Status{State: svc.StopPending}
				return false, 0
			}
		}
	}
}

func lavora(ctx context.Context) error {
	registro, err := apriRegistro(filepath.Join(cartella, "telecomando.log"))
	if err != nil {
		return err
	}
	defer registro.Close()
	log.SetOutput(registro)
	nome, _ := os.Hostname()
	a, err := agente.Nuovo(filepath.Join(cartella, "pc.json"), agente.Sistema{Nome: nome, Ritardo: time.Second,
		Presenza: func() p.Presenza {
			s := agente.Schede()
			s.Avvio = time.Now().Add(-windows.DurationSinceBoot()).Unix()
			return s
		}, Esegui: alimentazione})
	if err != nil {
		return err
	}
	os.Remove(filePorta())
	gettone := sicurezza.Casuale(32) // nuovo a ogni avvio
	if err := os.WriteFile(fileGettone(), []byte(gettone), 0o600); err != nil {
		return err
	}
	go a.Avvia(ctx)
	go func() { // il pannello è un accessorio: se non parte, i comandi funzionano lo stesso
		for ctx.Err() == nil {
			log.Printf("pannello: %v", servePannello(a, gettone))
			time.Sleep(time.Minute)
		}
	}()
	<-ctx.Done()
	return nil
}

// servePannello usa una porta libera qualsiasi: una fissa può essere già riservata (per esempio da WSL).
func servePannello(a *agente.Agente, gettone string) error {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer l.Close()
	if err := os.WriteFile(filePorta(), []byte(l.Addr().String()), 0o600); err != nil {
		return err
	}
	return (&http.Server{Handler: a.Pannello(l.Addr().String(), gettone),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second}).Serve(l)
}

// apriRegistro apre il log conservando solo il file precedente quando supera 1 MB.
func apriRegistro(f string) (*os.File, error) {
	if i, err := os.Stat(f); err == nil && i.Size() > 1<<20 {
		os.Rename(f, f+".vecchio")
	}
	return os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
}

// ---------- comandi di alimentazione ----------

func alimentazione(azione string) error {
	switch azione {
	case p.Spegni: // senza /f: Windows non chiude a forza i documenti non salvati
		return esegui("shutdown.exe", "/s", "/t", "0")
	case p.Riavvia:
		return esegui("shutdown.exe", "/r", "/t", "0")
	case p.Sospendi:
		return sospendi()
	}
	return errors.New("azione sconosciuta")
}

func sospendi() error {
	var t windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &t); err != nil {
		return err
	}
	defer t.Close()
	n, _ := windows.UTF16PtrFromString("SeShutdownPrivilege")
	tp := windows.Tokenprivileges{PrivilegeCount: 1}
	tp.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	if err := windows.LookupPrivilegeValue(nil, n, &tp.Privileges[0].Luid); err != nil {
		return err
	}
	if err := windows.AdjustTokenPrivileges(t, false, &tp, 0, nil, nil); err != nil {
		return err
	}
	// SetSuspendState(ibernazione=0, forza=0, disattivaRisveglio=0): il Wake-on-LAN resta attivo.
	r, _, err := windows.NewLazySystemDLL("powrprof.dll").NewProc("SetSuspendState").Call(0, 0, 0)
	if byte(r) == 0 {
		return fmt.Errorf("Windows ha rifiutato la sospensione: %w", err)
	}
	return nil
}

// ---------- installazione ----------

func fileGettone() string { return filepath.Join(cartella, "pannello.key") }
func filePorta() string   { return filepath.Join(cartella, "pannello.porta") }

// preparaCartella riserva la cartella dei dati a SYSTEM e Administrators. Alla prima installazione la crea
// da zero già protetta: un altro utente del PC potrebbe averla preparata prima con file suoi.
func preparaCartella(nuova bool) error {
	sd, err := windows.SecurityDescriptorFromString("O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return err
	}
	if nuova {
		if err := os.RemoveAll(cartella); err != nil {
			return err
		}
		c, err := windows.UTF16PtrFromString(cartella)
		if err != nil {
			return err
		}
		sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
		sa.Length = uint32(unsafe.Sizeof(*sa))
		return windows.CreateDirectory(c, sa)
	}
	padrone, _, err := sd.Owner()
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(cartella, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, padrone, nil, dacl, nil)
}

func installa() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(servizio)
	if e := preparaCartella(err != nil); e != nil {
		if s != nil {
			s.Close()
		}
		return e
	}
	if err != nil {
		s, err = m.CreateService(servizio, exe, mgr.Config{DisplayName: "PC Remote Control", StartType: mgr.StartAutomatic,
			Description: "Riceve dalla centralina di casa i comandi Spegni, Riavvia e Sospendi."})
		if err != nil {
			return err
		}
	}
	defer s.Close()
	rip := []mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second}, {Type: mgr.ServiceRestart, Delay: time.Minute}}
	if err := s.SetRecoveryActions(rip, 86400); err != nil {
		return err
	}
	if err := s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return err
	}
	// Wake-on-LAN sulle schede via cavo: se una scheda non lo supporta l'installazione prosegue.
	if err := powershell(`Get-NetAdapter -Physical | Where-Object MediaType -eq '802.3' | ` +
		`ForEach-Object { Set-NetAdapterPowerManagement -Name $_.Name -WakeOnMagicPacket Enabled -NoRestart -ErrorAction SilentlyContinue }; exit 0`); err != nil {
		annota("Wake-on-LAN: " + err.Error())
	}
	os.Remove(filePorta())
	return s.Start()
}

func apriServizio() (*mgr.Mgr, *mgr.Service, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, nil, err
	}
	s, err := m.OpenService(servizio)
	if err != nil {
		m.Disconnect()
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	return m, s, nil
}

func ferma() error {
	m, s, err := apriServizio()
	if s == nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	s.Control(svc.Stop)
	for range 50 {
		if st, err := s.Query(); err != nil || st.State == svc.Stopped {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("il servizio non si ferma")
}

func rimuovi() error {
	if err := ferma(); err != nil {
		return err
	}
	m, s, err := apriServizio()
	if s != nil {
		err = s.Delete()
		s.Close()
		m.Disconnect()
	}
	if err != nil {
		return err
	}
	return os.RemoveAll(cartella)
}

// rimuoviVecchia elimina la versione 1 (attività pianificata, regola firewall e file).
func rimuoviVecchia() error {
	return powershell(`$ErrorActionPreference='SilentlyContinue'
$b = Join-Path $env:ProgramData 'PCRemoteControl'
Stop-ScheduledTask -TaskName 'PCRemoteControl'
Unregister-ScheduledTask -TaskName 'PCRemoteControl' -Confirm:$false
Get-Process | Where-Object { $_.Path -like "$b\venv\*" } | Stop-Process -Force
Get-NetFirewallRule -DisplayName 'PCRemoteControl HTTPS' | Remove-NetFirewallRule
Start-Sleep -Seconds 1
if (Test-Path $b) { Remove-Item -Recurse -Force $b }
if ((Test-Path $b) -or (Get-ScheduledTask -TaskName 'PCRemoteControl')) { exit 1 } else { exit 0 }`)
}

func avvioRapidoNo() error {
	return esegui("reg.exe", "add", `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Power`, "/v", "HiberbootEnabled", "/t", "REG_DWORD", "/d", "0", "/f")
}

// pannello apre la pagina locale nel browser dell'utente. L'indirizzo contiene un gettone leggibile solo
// dagli amministratori: una copia autorizzata del programma lo legge e lo passa a questa.
func pannello() error {
	if windows.GetCurrentProcessToken().IsElevated() {
		u, err := indirizzoPannello()
		if err != nil {
			return err
		}
		return apri("open", u, "")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer l.Close()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	segreto := sicurezza.Casuale(32)
	if err := apri("runas", exe, "pannello-admin "+l.Addr().String()+" "+segreto); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return nil
		}
		return err
	}
	l.(*net.TCPListener).SetDeadline(time.Now().Add(40 * time.Second))
	for {
		c, err := l.Accept()
		if err != nil {
			return errors.New("La pagina non si è aperta.\nRiprova dal menu Start → PC Remote Control.")
		}
		c.SetDeadline(time.Now().Add(5 * time.Second))
		b, _ := io.ReadAll(io.LimitReader(c, 1024))
		c.Close()
		s, u, _ := strings.Cut(string(b), " ")
		if !sicurezza.Uguali(s, segreto) {
			continue
		}
		if u == "" { // la copia autorizzata ha già mostrato l'errore
			return nil
		}
		return apri("open", u, "")
	}
}

func pannelloAdmin() error {
	if len(os.Args) != 4 || !strings.HasPrefix(os.Args[2], "127.0.0.1:") {
		return errors.New("richiesta non valida")
	}
	u, err := indirizzoPannello()
	c, errC := net.DialTimeout("tcp4", os.Args[2], 5*time.Second)
	if errC != nil {
		return errors.Join(err, errC)
	}
	defer c.Close()
	if _, errC = io.WriteString(c, os.Args[3]+" "+u); err == nil {
		err = errC
	}
	return err
}

// indirizzoPannello aspetta che il servizio, magari appena avviato, sia pronto.
func indirizzoPannello() (string, error) {
	for fine := time.Now().Add(20 * time.Second); time.Now().Before(fine); {
		if i, err := os.ReadFile(filePorta()); err == nil {
			if c, err := net.DialTimeout("tcp4", string(i), time.Second); err == nil {
				c.Close()
				if g, err := os.ReadFile(fileGettone()); err == nil {
					return "http://" + string(i) + "/?t=" + string(g), nil
				}
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return "", errors.New("Il programma non risponde.\nRiavvia il PC; se non basta, esegui di nuovo l'installer.")
}

func apri(verbo, cosa, argomenti string) error {
	v, _ := windows.UTF16PtrFromString(verbo)
	c, _ := windows.UTF16PtrFromString(cosa)
	a, _ := windows.UTF16PtrFromString(argomenti)
	return windows.ShellExecute(0, v, c, a, nil, windows.SW_SHOWNORMAL)
}
