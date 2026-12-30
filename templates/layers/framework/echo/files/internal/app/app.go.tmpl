package app

import (
	"net/http"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
)

// New returns the routes of the service.
func New(settings Settings) http.Handler {
	router := echo.New()
	router.Use(middleware.Recover())
	ok := func(c *echo.Context) error { return c.JSON(http.StatusOK, map[string]string{"status": "ok"}) }
	router.GET("/health/live", ok)
	router.GET("/health/ready", ok)
	router.GET("/health/agent", func(c *echo.Context) error { return c.JSON(http.StatusOK, settings.Status()) })
	return router
}
