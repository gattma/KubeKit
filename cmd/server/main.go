package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"connection-master/internal/app"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	allowInsecureHTTP, err := strconv.ParseBool(app.Env("AUTH_ALLOW_INSECURE_HTTP", "false"))
	if err != nil {
		log.Fatal("invalid AUTH_ALLOW_INSECURE_HTTP")
	}
	auth, err := app.NewAuth(app.Env("AUTH_CREDENTIALS_DIR", "/etc/kubekit/auth"), allowInsecureHTTP)
	if err != nil {
		log.Fatal(err)
	}
	cfg, err := rest.InClusterConfig()
	if err != nil {
		log.Fatal(err)
	}
	openShiftConfig, err := app.OpenShiftConfigFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	if err := auth.ConfigureOpenShift(openShiftConfig, cfg); err != nil {
		log.Fatal(err)
	}
	cfg.Timeout = 15 * time.Second
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		log.Fatal(err)
	}
	a, err := app.New(ctx, client, strings.Split(os.Getenv("ALLOWED_NAMESPACES"), ","), app.Env("CURL_IMAGE", "connection-master-probe:0.1.0"), app.Env("CLUSTER_DOMAIN", "cluster.local"))
	if err != nil {
		log.Fatal(err)
	}
	a.APIServiceHost = os.Getenv("KUBERNETES_SERVICE_HOST")
	if a.ProbeLabelPatterns, err = app.ParseProbeLabelPatterns(os.Getenv("PROBE_LABEL_ALLOWED_KEY_PATTERNS")); err != nil {
		log.Fatal(err)
	}
	debugConfig, err := app.DebugConfigFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	if err := a.ConfigureDebug(debugConfig, cfg, auth); err != nil {
		log.Fatal(err)
	}
	enabled, err := strconv.ParseBool(app.Env("SEALED_SECRETS_ENABLED", "false"))
	if err != nil {
		log.Fatal("invalid SEALED_SECRETS_ENABLED")
	}
	if enabled {
		namespace := os.Getenv("SEALED_SECRETS_OPERATOR_NAMESPACE")
		if namespace == "" || len(validation.IsDNS1123Label(namespace)) > 0 {
			log.Fatal("SEALED_SECRETS_OPERATOR_NAMESPACE must be a valid namespace")
		}
		sealedClient, err := dynamic.NewForConfig(cfg)
		if err != nil {
			log.Fatal(err)
		}
		a.ConfigureSealedSecrets(sealedClient, namespace)
	}
	server := &http.Server{Addr: app.Env("LISTEN_ADDR", ":8080"), Handler: auth.Wrap(a.Handler(app.Env("STATIC_DIR", "web/dist"))), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		server.Shutdown(c)
	}()
	log.Printf("listening on %s", server.Addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
