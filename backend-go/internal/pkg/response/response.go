package response

import "github.com/gin-gonic/gin"

func Send(c *gin.Context, status, code int, message string, data any) {
	c.JSON(status, gin.H{"code": code, "message": message, "trace_id": c.GetString("trace_id"), "data": data})
}
func OK(c *gin.Context, data any) { Send(c, 200, 0, "ok", data) }
func Fail(c *gin.Context, status, code int, message string) {
	Send(c, status, code, message, nil)
	c.Abort()
}
