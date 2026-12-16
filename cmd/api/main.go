package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	// 1. Logger estructurado (estándar de producción)
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	// 2. Cadena de conexión a PostgreSQL (coincide con docker-compose.yml)
	dbURL := "postgres://hookrelay:hookrelay_dev_password@localhost:5432/hookrelay?sslmode=disable"

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 3. Abrimos un pool de conexiones (reutiliza conexiones en lugar de abrir por petición)
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		logger.Error("No se pudo crear el pool debase de datos", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	// Verificamos que PostgreSQL relamene responda antes de abrir el servidor
	if err := pool.Ping(ctx); err != nil {
		logger.Error("No se pudo conectar a postgreSQL", "error", err)
		os.Exit(1)
	}
	logger.Info("Conectado a postgreSQL correctamente")

	// 4. Definimos nuestas rutas HTTP usanod el router nativo de Go
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		// Comprobamos en tiempo real si la DB sigue viva
		if err = pool.Ping(r.Context()); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "unhealthy"})
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":   "ok",
			"database": "connected",
		})
	})

	server := &http.Server{
		Addr:         ":8080",
		Handler:      mux,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	// 5. Arrancamos el servidor en una goroutine para no bloquear el cierre limpio
	go func() {
		logger.Info("Servidor escuchando", "addr", server.Addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("Error fatal en servidor http", "error", err)
			os.Exit(1)
		}
	}()

	// 6. GraceFul shutdown: esperamos Ctrl+C o señal de apagado
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("Apagando el servidor de forma segura...")
	shutdwonCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()

	if err := server.Shutdown(shutdwonCtx); err != nil {
		logger.Error("Error durante el apagado", "error", err)
	}
	logger.Info("Servidor detenido")
}
