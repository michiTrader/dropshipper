// Command saas-auth provides the isolated OAuth/workspace-registry API.
// It does NOT start the legacy Motor, WhatsApp or orders.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/michiTrader/dropshipper/motor/internal/saasauth"
	"github.com/michiTrader/dropshipper/motor/internal/saascloud"
	"github.com/michiTrader/dropshipper/motor/internal/tenancy"
)

func run() error {
	origin := os.Getenv("SAAS_PUBLIC_ORIGIN")
	if err := saasauth.ValidateOrigin(origin); err != nil {
		return err
	}
	path := os.Getenv("SAAS_REGISTRY_PATH")
	if path == "" || !filepath.IsAbs(path) {
		return errors.New("SAAS_REGISTRY_PATH debe ser una ruta absoluta independiente")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	registry, err := tenancy.Open(path)
	if err != nil {
		return err
	}
	defer registry.Close()
	var service *saasauth.Server
	pilotDigest := os.Getenv("SAAS_PILOT_KEY_SHA256")
	googleID, googleSecret := os.Getenv("SAAS_GOOGLE_CLIENT_ID"), os.Getenv("SAAS_GOOGLE_CLIENT_SECRET")
	ownerEmail, googleOnly := os.Getenv("SAAS_PILOT_GOOGLE_EMAIL"), os.Getenv("SAAS_PILOT_GOOGLE_ONLY")
	if googleOnly != "" && googleOnly != "0" && googleOnly != "1" {
		return errors.New("SAAS_PILOT_GOOGLE_ONLY inválido")
	}
	if ownerEmail != "" && (pilotDigest == "" || googleID == "" || googleSecret == "") ||
		googleOnly == "1" && ownerEmail == "" ||
		pilotDigest != "" && ownerEmail == "" && (googleID != "" || googleSecret != "") {
		return errors.New("configuración de acceso privado Google incompleta")
	}
	if pilotDigest != "" && ownerEmail == "" {
		service, err = saasauth.NewPilot(ctx, origin, registry, pilotDigest)
	} else {
		discoveryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		google, e := saasauth.NewGoogle(discoveryCtx, googleID, googleSecret, origin+saasauth.CallbackPath)
		cancel()
		if e != nil {
			return errors.New("no se pudo configurar Google OIDC")
		}
		if pilotDigest != "" {
			service, err = saasauth.NewPilotGoogle(ctx, origin, registry, pilotDigest, google, ownerEmail, googleOnly != "1")
		} else {
			service, err = saasauth.New(origin, registry, google)
		}
	}
	if err != nil {
		return err
	}
	if os.Getenv("DS_TEAM_ACCESS") == "1" {
		if err := service.EnablePrivateTeams(); err != nil {
			return err
		}
	}
	// Explicit administrator-only opt-in. Never mix this preview with live
	// integrations or a Google account registry. Workers have synthetic data only.
	if raw := os.Getenv("SAAS_SYNTHETIC_WORKSPACES"); raw != "" {
		if pilotDigest == "" || os.Getenv("SAAS_WHATSAPP_KEY") != "" || os.Getenv("SAAS_WHATSAPP_GRAPH_VERSION") != "" ||
			os.Getenv("SAAS_WHATSAPP_APP_SECRET") != "" || os.Getenv("SAAS_WHATSAPP_VERIFY_TOKEN") != "" {
			return errors.New("la vista sintética requiere un piloto privado sin integraciones externas")
		}
		closePreview, e := configurePreview(ctx, service, raw, os.Getenv("SAAS_SYNTHETIC_AUTO") == "1")
		if e != nil {
			return e
		}
		defer closePreview()
	}
	if workspace, key := os.Getenv("SAAS_LEGACY_WORKSPACE"), os.Getenv("DS_PRIVATE_BRIDGE_KEY"); workspace != "" || key != "" {
		if os.Getenv("SAAS_SYNTHETIC_WORKSPACES") != "" {
			return errors.New("desactiva las vistas sintéticas antes de abrir el Motor real")
		}
		if err := service.ConfigurePrivateLegacyBridge(ctx, workspace, key); err != nil {
			return err
		}
	}
	// A root-configured real worker allowlist is read-only and opt-in.
	if raw := os.Getenv("SAAS_REAL_WORKERS"); raw != "" {
		if os.Getenv("SAAS_SYNTHETIC_WORKSPACES") != "" || os.Getenv("SAAS_SYNTHETIC_AUTO") == "1" {
			return errors.New("desactiva la vista sintética antes de configurar Motores reales aislados")
		}
		if err := configureRealWorkers(ctx, service, registry, raw); err != nil {
			return err
		}
	}
	// Optional pilot feature. Refuse incomplete configuration and never log secrets.
	if encodedKey, version := os.Getenv("SAAS_WHATSAPP_KEY"), os.Getenv("SAAS_WHATSAPP_GRAPH_VERSION"); encodedKey != "" || version != "" {
		key, e := base64.StdEncoding.Strict().DecodeString(encodedKey)
		if e != nil || len(key) != 32 {
			return errors.New("configuración de cifrado WhatsApp inválida")
		}
		verifier, e := saascloud.NewVerifier(version)
		if e != nil {
			return errors.New("configuración Graph API inválida")
		}
		if e = service.ConfigureWhatsAppCloud(key, verifier); e != nil {
			return e
		}
		clear(key)
	}
	if secret, token := os.Getenv("SAAS_WHATSAPP_APP_SECRET"), os.Getenv("SAAS_WHATSAPP_VERIFY_TOKEN"); secret != "" || token != "" {
		if err := service.ConfigureWebhook(secret, token); err != nil {
			return err
		}
	}
	server := &http.Server{
		Addr: "127.0.0.1:18081", Handler: service.Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	log.Print("Registro SaaS escuchando en loopback:18081; Motor legado no iniciado")
	err = server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func main() {
	// Registry path and secrets are provisioned externally, never committed.
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
