package manager

import (
	"context"
	"embed"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"vman/internal/server"
)

// The root executable owns the embedded files and linker flags.
var web embed.FS

func Main(files embed.FS, defaultMachinesDir, version, revision string) {
	web = files
	buildVersion, buildRevision = version, revision
	mode := "serve"
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	if mode == "preview" {
		preview(defaultMachinesDir)
		return
	}
	if mode != "serve" && mode != "doctor" && mode != "runtime" {
		log.Fatal("usage: vman [serve|runtime|doctor|preview]")
	}
	flags := flag.NewFlagSet(mode, flag.ExitOnError)
	if defaultMachinesDir == "" {
		defaultMachinesDir = "/data/machines"
	}
	inherited := flags.Bool("inherited-lock", false, "use the startup lock passed by serve")
	external := flags.Bool("external-runtime", false, "require a separately supervised VM runtime")
	dir := flags.String("dir", defaultMachinesDir, "private VMAN directory")
	ownerEmail := flags.String("owner", "", "owner login for initial setup")
	var dashboard server.Config
	flags.IntVar(&dashboard.Port, "port", 8443, "HTTPS port or local SSH forward port in SSH-only mode")
	flags.StringVar(&dashboard.Socket, "ssh-socket", "", "Unix socket for SSH dashboard access")
	flags.StringVar(&dashboard.Accounts, "ssh-accounts", "", "comma-separated SSH user=VMAN login mappings")
	flags.BoolVar(&dashboard.TailscaleHTTPS, "tailscale-https", false, "keep Tailscale HTTPS enabled alongside --ssh-socket")
	flags.IntVar(&dashboard.SSHPort, "ssh-port", 0, "expected local forward port (default 14321 alongside HTTPS, otherwise --port)")
	direct := &dashboard.Direct
	flags.StringVar(&direct.Host, "https-host", "", "DNS name for direct HTTPS")
	flags.StringVar(&direct.IP, "https-ip", "", "IPv4 address for direct HTTPS")
	flags.StringVar(&direct.Cert, "cert", "", "TLS certificate chain")
	flags.StringVar(&direct.Key, "key", "", "TLS private key")
	flags.StringVar(&direct.Logins, "login-dir", "", "private dashboard login directory")
	flags.Parse(os.Args[min(len(os.Args), 2):])
	if mode == "runtime" {
		os.Setenv("TMPDIR", *dir+"/tmp")
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		if err := runRuntime(ctx, *dir, *inherited); err != nil {
			log.Fatal(err)
		}
		return
	}
	var bootArgs []string
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "owner", "dir", "external-runtime", "inherited-lock":
		default:
			bootArgs = append(bootArgs, "--"+f.Name+"="+f.Value.String())
		}
	})
	if err := start(mode, *dir, *ownerEmail, dashboard, *external, bootArgs); err != nil {
		log.Fatal(err)
	}
}
