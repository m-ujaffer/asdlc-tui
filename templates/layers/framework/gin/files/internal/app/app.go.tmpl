package app

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// New returns the routes of the service.
func New(settings Settings) http.Handler {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())
	ok := func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"status": "ok"}) }
	router.GET("/health/live", ok)
	router.GET("/health/ready", ok)
	router.GET("/health/agent", func(c *gin.Context) { c.JSON(http.StatusOK, settings.Status()) })
	return router
}
