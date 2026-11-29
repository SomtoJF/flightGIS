package main

import (
	"log"
	"os"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/somtoJF/flightGIS/internal/endpoints/health"
	"github.com/somtoJF/flightGIS/internal/initializers"
	"github.com/somtoJF/flightGIS/internal/initializers/env"
)

func init() {
	err := env.LoadEnvVariables()
	if err != nil {
		log.Fatal(err)
	}
}

func main() {

	dependencies, err := initializers.MakeDependencies()
	if err != nil {
		log.Fatal(err)
	}
	defer dependencies.Cleanup()

	gin.SetMode(gin.ReleaseMode)
	r := gin.Default()

	environment := os.Getenv("ENVIRONMENT")
	var allowedOrigins []string
	if environment == "production" {
		allowedOrigins = []string{"https://produrl.com"}
	} else {
		allowedOrigins = []string{"http://localhost:3000"}
	}

	// AllowOriginFunc: gin-contrib/cors returns 403 when Origin is set and not
	// allowed. Extension side-panel fetches send Origin: chrome-extension://…;
	// host_permissions only bypass browser CORS checks, not this server reject.
	r.Use(cors.New(cors.Config{
		AllowOriginFunc: func(origin string) bool {
			for _, o := range allowedOrigins {
				if o == origin {
					return true
				}
			}
			return false
		},
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS", "PATCH"},
		AllowHeaders:     []string{"Content-Type", "Authorization"},
		AllowCredentials: true,
	}))

	healthEndpoint := health.NewEndpoint()
	r.GET("/health", healthEndpoint.HealthCheck)

	defer func() {
		if r := recover(); r != nil {
			log.Printf("Recovered from panic: %v", r)
			dependencies.Cleanup()
			panic(r)
		}
	}()

	port := os.Getenv("PORT")
	if port == "" {
		port = "4000"
	}

	log.Printf("Starting server on port %s", port)
	if err := r.Run(":" + port); err != nil {
		log.Panicf("error: %s", err)
	}

}
