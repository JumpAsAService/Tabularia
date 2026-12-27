package api

import "github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"

// The reference of Administration → Monitoring (monitoring.go).

func init() {
	docRoutes(apidocs.Op{
		Method: "GET", Path: "/admin/monitoring", Tag: "performance", Summary: "Monitoring",
		Description: "How the installation is doing, now and over a period: memory, processor, jobs, run durations, previews, storage. " +
			"`status` is `off` (no metrics store is set: only `minutes` and `now` come with it), `ok`, or `unreachable` (the store did not answer: " +
			"still a 200, with the runs, which are read from the database, and the other figures null or empty). " +
			"`capacity` says what the capacity is: `machine`, the machine's, or `limits`, the sum of the containers' limits. " +
			"In `charts`, `start` is the first point in epoch milliseconds and `step` the milliseconds between two; each series has one value a point, null where nothing was measured, " +
			"in bytes, cores, jobs, or seconds (`runs` and `previews`); a series never measured is left out. " +
			"The answer for a period is shared for 10 seconds. Administrators and observers.",
		Query: []apidocs.Param{{Name: "minutes", Type: "integer", Description: "The period: an hour (default), a day, a week or 30 days",
			Enum: []any{60, 1440, 10080, 43200}}},
		Responses: []apidocs.Resp{apidocs.OK(MonitoringOut{}), apidocs.Err(403, "Not an administrator or an observer"),
			apidocs.Err(422, "`minutes` is not one of the periods")},
	})
}
