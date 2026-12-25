package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"

	"github.com/gin-gonic/gin"
)

func SetVideoRouter(router *gin.Engine) {
	videoSharedRouter := router.Group("/v1")
	videoSharedRouter.Use(middleware.RouteTag("relay"))
	videoSharedRouter.Use(middleware.TokenAuth())
	videoSharedRouter.Use(middleware.SystemPerformanceCheck())
	videoSharedRouter.POST(
		"/video/generations",
		// Fork: the legacy path predates the plugin endpoints and is not in
		// the protocol index, so the pin below never matched it and the
		// plugin fell back to the channel type — which a New API gateway
		// channel (type 60) has no mapping for ("invalid api platform: 60").
		// Serve it as /v1/videos so the plugin is resolved from the model
		// exactly like the new path; the original URI is untouched.
		func(c *gin.Context) {
			c.Request.URL.Path = "/v1/videos"
			c.Next()
		},
		middleware.PinTaskPluginEndpoint(),
		middleware.TaskPluginEndpointOnly(middleware.ModelRequestRateLimit()),
		middleware.PrepareTaskPluginEndpoint(),
		middleware.Distribute(),
		middleware.GeoBlock(), // Fork: enforce model region restrictions.
		func(c *gin.Context) {
			controller.RelayTaskPluginEndpoint(c, controller.RelayTask)
		},
	)

	videoV1Router := router.Group("/v1")
	videoV1Router.Use(middleware.RouteTag("relay"))
	videoV1Router.Use(middleware.TokenAuth(), middleware.Distribute())
	{
		videoV1Router.GET("/video/generations/:task_id", controller.RelayTaskFetch)
		// Fork: restrict remix submissions, leaving fetches unchanged.
		videoV1Router.POST("/videos/:video_id/remix", middleware.GeoBlock(), controller.RelayTask)
	}
}
