package main

import (
	"log"
	"os"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	chatagent "github.com/somtoJF/flightGIS/internal/agents/chat"
	"github.com/somtoJF/flightGIS/internal/agents/tools"
	"github.com/somtoJF/flightGIS/internal/airspace"
	"github.com/somtoJF/flightGIS/internal/endpoints/auth"
	"github.com/somtoJF/flightGIS/internal/endpoints/chat"
	"github.com/somtoJF/flightGIS/internal/endpoints/health"
	"github.com/somtoJF/flightGIS/internal/initializers"
	"github.com/somtoJF/flightGIS/internal/initializers/env"
	"github.com/somtoJF/flightGIS/internal/weather"
)

func init() {
	err := env.LoadEnvVariables()
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	secret := os.Getenv("AUTH_JWT_SECRET")
	if secret == "" {
		log.Fatal("AUTH_JWT_SECRET environment variable is not set")
	}

	dependencies, err := initializers.MakeDependencies()
	if err != nil {
		log.Fatal(err)
	}
	defer dependencies.Cleanup()

	gin.SetMode(gin.ReleaseMode)
	r := gin.Default()

	production := os.Getenv("ENVIRONMENT") == "production"
	clientOrigin := os.Getenv("CLIENT_ORIGIN")
	if clientOrigin == "" && !production {
		clientOrigin = "http://localhost:3000"
	}
	if clientOrigin == "" {
		log.Fatal("CLIENT_ORIGIN environment variable is not set")
	}
	r.Use(cors.New(cors.Config{
		AllowOriginFunc:  func(origin string) bool { return origin == clientOrigin },
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS", "PATCH"},
		AllowHeaders:     []string{"Content-Type", "Authorization"},
		AllowCredentials: true,
	}))

	healthEndpoint := health.NewEndpoint()
	r.GET("/health", healthEndpoint.HealthCheck)
	authEndpoint := auth.NewEndpoint(dependencies.GetDB(), secret, production)
	authEndpoint.RegisterRoutes(r)
	agent := chatagent.NewAgent(dependencies.GetAIPIClient(), os.Getenv("CHAT_MODEL"), tools.NewGeoapify(os.Getenv("GEOAPIFY_API_KEY")), airspace.Planner{DB: dependencies.GetDB(), Terrain: airspace.NewCopernicusDEM(),
		Weather: weather.NewOpenMeteo(os.Getenv("OPEN_METEO_ENDPOINT"), os.Getenv("OPEN_METEO_API_KEY"))}).
		WithWebSearch(tools.NewWebSearch(os.Getenv("SERPER_API_KEY")))
	chat.NewEndpoint(dependencies.GetDB(), agent, clientOrigin).RegisterRoutes(r, authEndpoint.RequireUser)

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
