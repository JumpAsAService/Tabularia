package api

import "github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"

// The reference of the home page, the flow editor's menu and Explore's «Recent» (see
// openapi_registry.go). All are preferences of the person, not of the data: an observer keeps
// them as well, and a read-only API token cannot change them.

// homeLayoutBody is the body of PUT /home as cleanHome reads it: no other field is accepted,
// and each widget needs its id, type and place (x, y, w, h); `options` are the type's own.
var homeLayoutBody = apidocs.Raw{
	"type": "object", "additionalProperties": false, "required": []any{"v", "widgets"},
	"properties": map[string]any{
		"v": map[string]any{"type": "integer", "enum": []any{homeVersion}},
		"widgets": map[string]any{"type": "array", "maxItems": homeMaxWidgets, "items": map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"id", "type", "x", "y", "w", "h"},
			"properties": map[string]any{
				"id":   map[string]any{"type": "string", "description": "1 to 32 lowercase letters, digits or dashes, unique in the layout"},
				"type": map[string]any{"type": "string"},
				"x":    map[string]any{"type": "integer"}, "y": map[string]any{"type": "integer"},
				"w": map[string]any{"type": "integer"}, "h": map[string]any{"type": "integer"},
				"options": map[string]any{"type": "object"},
			}}},
	},
}

// flowShortcutsIn is the body of PUT /users/me/flow-shortcuts.
type flowShortcutsIn struct {
	Shortcuts *[]string `json:"shortcuts"`
}

func init() {
	favKind := map[string]string{"kind": "string"}
	docRoutes(
		apidocs.Op{
			Method: "GET", Path: "/users/me/flow-shortcuts", Tag: "users", Summary: "Get Flow Shortcuts",
			Description: "The transformations the person keeps in the flow editor's right-click menu, in their order. `shortcuts` is null while never chosen: the interface's defaults then apply.",
			Responses:   []apidocs.Resp{apidocs.OK(flowShortcutsOut{})},
		},
		apidocs.Op{
			Method: "PUT", Path: "/users/me/flow-shortcuts", Tag: "users", Summary: "Set Flow Shortcuts",
			Description: "Saves the menu: null goes back to the defaults, otherwise a list of at most eight known operations, each once.",
			Body:        flowShortcutsIn{}, BodyRequired: []string{"shortcuts"},
			Responses: []apidocs.Resp{apidocs.OK(flowShortcutsOut{}), apidocs.Err(422, "More than eight, an unknown operation, or one twice"), shareTooLarge()},
		},
		apidocs.Op{
			Method: "GET", Path: "/explore/recent", Tag: "search", Summary: "Recent Objects",
			Description: "The objects the person changed last, the newest first: those they saved a version of, or own. Only what they may read now.",
			Query:       []apidocs.Param{{Name: "limit", Type: "integer", Description: "At most this many, from 1 to 20 (default 6)"}},
			Responses:   []apidocs.Resp{apidocs.OK(RecentOut{}), apidocs.Invalid()},
		},
		apidocs.Op{
			Method: "GET", Path: "/home", Tag: "home", Summary: "Get Home",
			Description: "The grid of widgets of the person's home page. Without a saved layout, the default one (`is_default`). `available` lists the widget types they may add.",
			Responses:   []apidocs.Resp{apidocs.OK(HomeOut{})},
		},
		apidocs.Op{
			Method: "PUT", Path: "/home", Tag: "home", Summary: "Save Home",
			Description: "Saves the layout (`v` is 1, at most 30 widgets, 64 KB). Each widget type validates its own options. A layout grants nothing: what a widget shows comes from the endpoints of the pages it mirrors.",
			Body:        homeLayoutBody,
			Responses:   []apidocs.Resp{apidocs.OK(HomeOut{}), shareTooLarge(), apidocs.Err(422, "The layout is not valid: the sentence says what is wrong")},
		},
		apidocs.Op{
			Method: "POST", Path: "/home/reset", Tag: "home", Summary: "Reset Home",
			Description: "Forgets the saved layout: the default one applies again.",
			Responses:   []apidocs.Resp{apidocs.OK(HomeOut{})},
		},
		apidocs.Op{
			Method: "GET", Path: "/home/favourites", Tag: "home", Summary: "List Favourites",
			Description: "The objects the person pinned, in the order they pinned them, those they may still read.",
			Responses:   []apidocs.Resp{apidocs.OK(FavouritesOut{})},
		},
		apidocs.Op{
			Method: "PUT", Path: "/home/favourites/{kind}/{object_id}", Tag: "home", Summary: "Pin Favourite", PathTypes: favKind,
			Description: "Pins an object the person may read. `kind` is one of flow, group, sql, script, notebook, report, dashboard, view, datasource, dataapi. Answers the list as it is now.",
			Responses: []apidocs.Resp{apidocs.OK(FavouritesOut{}), apidocs.Err(404, "Not a kind, or no such object, or one the person may not read"),
				apidocs.Err(409, "The home page holds its most favourites already")},
		},
		apidocs.Op{
			Method: "DELETE", Path: "/home/favourites/{kind}/{object_id}", Tag: "home", Summary: "Unpin Favourite", PathTypes: favKind,
			Description: "Unpins an object (one that is not pinned is no error). Answers the list as it is now.",
			Responses:   []apidocs.Resp{apidocs.OK(FavouritesOut{}), apidocs.Err(404, "Not a kind")},
		},
		apidocs.Op{
			Method: "GET", Path: "/home/next-runs", Tag: "home", Summary: "Next Runs",
			Description: "The schedules due in the next hours, soonest first, at most 50, among what the person may see. A schedule already late (its time past, the scheduler about to take it) is listed too.",
			Query: []apidocs.Param{
				{Name: "hours", Type: "integer", Description: "Look this far ahead, from 1 to 168 (default 24); another value is a 422"},
				{Name: "scope", Description: "`all` (default) or `mine`: only the person's own", Enum: []any{"all", "mine"}}},
			Responses: []apidocs.Resp{apidocs.OK(NextRunsOut{}), apidocs.Err(422, "`hours` or `scope` is not valid")},
		},
		apidocs.Op{
			Method: "GET", Path: "/home/flow-runs", Tag: "home", Summary: "Flow Runs",
			Description: "The last runs of up to five flows, for the home page's widget. Without `flows`, the four flows that ran most in the last 30 days among those the person may see. Only runs of the whole flow count: a node tried from the editor and trial runs are left out.",
			Query: []apidocs.Param{
				{Name: "flows", Description: "The flows' ids, separated by commas (at most five); none: the busiest flows"},
				{Name: "runs", Type: "integer", Description: "How many runs of each, from 5 to 50 (default 20)"}},
			Responses: []apidocs.Resp{apidocs.OK(FlowRunsOut{}), apidocs.Err(422, "`runs` or `flows` is not valid")},
		},
	)
}
