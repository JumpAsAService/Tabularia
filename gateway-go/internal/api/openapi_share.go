package api

import (
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/sharelinks"
)

// The reference of the share links (see openapi_registry.go): the creators' side, with a
// session, and the recipient's side, with no account. These types only describe what the
// handlers write as maps; the shapes that are structs in the handlers are drawn from those.

// shareLinksOut is GET /share-links.
type shareLinksOut struct {
	Enabled       bool      `json:"enabled"`
	CanManage     bool      `json:"can_manage"`
	CanCreate     bool      `json:"can_create"`
	MaxDays       int       `json:"max_days"`
	Downloads     []string  `json:"downloads"`
	PublicBaseURL string    `json:"public_base_url"`
	Links         []linkOut `json:"links"`
}

// shareLinkCreatedOut is the 201 of POST /share-links: the only time the token is shown.
type shareLinkCreatedOut struct {
	Link  linkOut `json:"link"`
	Token string  `json:"token"`
	Path  string  `json:"path"`
}

// adminShareLinksOut is GET /admin/share-links.
type adminShareLinksOut struct {
	Settings      sharelinks.Settings `json:"settings"`
	PublicBaseURL string              `json:"public_base_url"`
	Links         []linkOut           `json:"links"`
}

// shareFrameOut is GET /share/{token}/frame.
type shareFrameOut struct {
	Available      bool   `json:"available"`
	Embeddable     bool   `json:"embeddable"`
	FrameAncestors string `json:"frame_ancestors"`
}

type sharePasswordRules struct {
	MaxBytes  int `json:"max_bytes"`
	MinLength int `json:"min_length"`
}

// shareSessionOut is POST /share/{token}/session: an embeddable link answers with its session
// secret; a link with a password sets the session's cookie and says whether the recipient
// must now choose a password of their own.
type shareSessionOut struct {
	ChangePassword *bool               `json:"change_password,omitempty"`
	ExpiresAt      *time.Time          `json:"expires_at,omitempty"`
	Rules          *sharePasswordRules `json:"rules,omitempty"`
	Session        string              `json:"session,omitempty"`
}

// shareRefusal is an answer {"detail", "code"} the page tells apart by its code.
type shareRefusal struct {
	Code       string `json:"code,omitempty"`
	Detail     string `json:"detail"`
	RetryAfter int    `json:"retry_after,omitempty"`
}

// shareAboutOut is GET /share/{token}: what the page shows. The fields are in the order the
// answer's keys sort in.
type shareAboutOut struct {
	// the object's definition, with its datasets' names and no source
	Content     pyjson.Object       `json:"content"`
	Description string              `json:"description"`
	Downloads   []string            `json:"downloads"`
	Embeddable  bool                `json:"embeddable"`
	ExpiresAt   time.Time           `json:"expires_at"`
	HasComment  bool                `json:"has_comment"`
	Kind        string              `json:"kind"`
	Label       string              `json:"label"`
	Name        string              `json:"name"`
	Params      map[string][]string `json:"params"`
}

// shareRenderIn is the body of POST /share/{token}/render.
type shareRenderIn struct {
	Format string         `json:"format"`
	Params map[string]any `json:"params"`
	State  map[string]any `json:"state"`
	Clicks []any          `json:"clicks"`
}

// shareCommentIn is the body of POST /share/{token}/comment: only the parameters are read.
type shareCommentIn struct {
	Params map[string]any `json:"params"`
}

// shareRenderOut is the 200 of POST /share/{token}/render: a handle for the exports routes.
// The file's name is never null: the engine's, or the object's name with the format's extension.
type shareRenderOut struct {
	Filename string `json:"filename"`
	TaskID   string `json:"task_id"`
}

// shareCommentOut is the 200 of POST /share/{token}/comment.
type shareCommentOut struct {
	Comments  map[string]any      `json:"comments"`
	Stale     bool                `json:"stale"`
	Available bool                `json:"available"`
	Given     map[string][]string `json:"given,omitempty"`
	At        *time.Time          `json:"at,omitempty"`
}

const shareRecipient = "The recipient has no account: the link's token in the path is the credential. "

const shareSessionNote = "A link with a password also needs its session: the cookie set by POST /share/{token}/session " +
	"(an embeddable link: the secret it answers with, in the X-Tabularia-Share-Session header). "

const shareCSRFNote = "A POST needs the X-Tabularia-Csrf header (any value). "

const shareGone = "An unknown, expired, revoked, locked or suspended link is 404 «not available», the same for all of them."

// shareTooLarge is the 413 of a body past the router's limit, which every route that reads one has.
func shareTooLarge() apidocs.Resp { return apidocs.Err(413, "The body is larger than 8 MB") }

func shareUnavailable() apidocs.Resp { return apidocs.Err(404, shareGone) }

func shareNeedsSession() apidocs.Resp {
	return apidocs.Resp{Code: 401, Description: "No open session for the link: the password is asked (`code` is «session»)", Body: shareRefusal{}}
}

func shareNeedsCSRF() apidocs.Resp {
	return apidocs.Err(403, "The X-Tabularia-Csrf header is missing, or this link does not allow that download")
}

func init() {
	token := map[string]string{"token": "string"}
	tokenHandle := map[string]string{"token": "string", "handle": "string"}
	docRoutes(
		apidocs.Op{
			Method: "GET", Path: "/share-links", Tag: "share-links", Summary: "List Share Links",
			Description: "What the sharing dialog of a report or a dashboard needs: the switch, whether this person may make links, " +
				"and the links of the object (listed only to whoever has MANAGE on its folder, or an administrator). " +
				"A link's token and password are never listed.",
			Query: []apidocs.Param{
				{Name: "kind", Required: true, Enum: []any{"report", "dashboard"}, Description: "The kind of the object"},
				{Name: "object_id", Type: "integer", Required: true, Description: "The object's id"},
			},
			Responses: []apidocs.Resp{apidocs.OK(shareLinksOut{}), apidocs.Err(404, "No such object, or this person does not see it")},
		},
		apidocs.Op{
			Method: "POST", Path: "/share-links", Tag: "share-links", Summary: "Create Share Link",
			Description: "Makes a link to a report or a dashboard. Needs MANAGE on the object's folder (or an administrator) and a session " +
				"from the interface: an API token is refused. A link has either a temporary password (the recipient chooses their own on " +
				"the first visit) or is embeddable (no password, shown only on the `origins` given, and `confirmed` must be true). " +
				"The token is in the answer once and cannot be read again.",
			Body: shareLinkIn{}, BodyRequired: []string{"kind", "object_id"},
			Responses: []apidocs.Resp{
				shareTooLarge(),
				{Code: 201, Description: "The link and its token", Body: shareLinkCreatedOut{}},
				apidocs.Err(403, "Made with an API token, share links are switched off, or no MANAGE on the folder"),
				apidocs.Err(404, "No such object, or this person does not see it"),
				apidocs.Err(422, "A value is not valid (label, expiry, parameters, downloads, the temporary password, origins), an embeddable link is not confirmed, or the object reads a semantic model whose rows depend on who looks (it has row rules)"),
			},
		},
		apidocs.Op{
			Method: "POST", Path: "/share-links/{link_id}/password", Tag: "share-links", Summary: "Reset Share Link Password",
			Description: "Sets a new temporary password; the sessions open on the link close, the failed attempts that locked it are forgotten (the link is unlocked) and the recipient chooses a password again. " +
				"Needs MANAGE on the object's folder, or an administrator, and a session from the interface.",
			Body: shareLinkPasswordIn{}, BodyRequired: []string{"password"},
			Responses: []apidocs.Resp{
				apidocs.NoContent(), shareTooLarge(),
				apidocs.Err(403, "Made with an API token"),
				apidocs.Err(404, "No such link, or this person may not manage it"),
				apidocs.Err(409, "The link is revoked"),
				apidocs.Err(422, "The link is embeddable, or the password is too weak"),
			},
		},
		apidocs.Op{
			Method: "POST", Path: "/share-links/{link_id}/revoke", Tag: "share-links", Summary: "Revoke Share Link",
			Description: "Ends the link at once. Revoking a link that is revoked already changes nothing. " +
				"Needs MANAGE on the object's folder, or an administrator.",
			Responses: []apidocs.Resp{apidocs.NoContent(), apidocs.Err(404, "No such link, or this person may not manage it")},
		},
		apidocs.Op{
			Method: "GET", Path: "/admin/share-links", Tag: "share-links", Summary: "List All Share Links",
			Description: "The switch, the limits and every link of the installation, with the object each one shows. " +
				"For administrators, and observers (read only).",
			Responses: []apidocs.Resp{apidocs.OK(adminShareLinksOut{}), apidocs.Err(403, "Not an administrator or an observer")},
		},
		apidocs.Op{
			Method: "PUT", Path: "/admin/share-links/settings", Tag: "share-links", Summary: "Save Share Link Settings",
			Description: "The switch, the longest life of a link (days) and the cap of AI comments a link may ask for in an hour. " +
				"`updated_at` and `updated_by` are written by the gateway and ignored if sent.",
			Auth: apidocs.AuthAdmin, Body: sharelinks.Settings{}, BodyRequired: []string{"enabled", "max_days", "ai_comments_per_hour"},
			Responses: []apidocs.Resp{apidocs.OK(sharelinks.Settings{}), shareTooLarge(), apidocs.Err(422, "A value is out of range")},
		},

		// the recipient's side
		apidocs.Op{
			Method: "GET", Path: "/share/{token}/frame", Tag: "share", Summary: "Share Frame",
			Description: shareRecipient + "For the interface's own server: whether the link answers, whether it is embeddable and the " +
				"`frame-ancestors` its page must be sent with. An unavailable link is a 200 with `available` false, never a 404. " +
				"`dest` is the browser's Sec-Fetch-Dest of the page, for the audit of an embeddable link opened outside a frame.",
			Auth: apidocs.AuthNone, PathTypes: token,
			Query:     []apidocs.Param{{Name: "dest", Description: "The page's Sec-Fetch-Dest"}},
			Responses: []apidocs.Resp{apidocs.OK(shareFrameOut{})},
		},
		apidocs.Op{
			Method: "POST", Path: "/share/{token}/session", Tag: "share", Summary: "Open Share Session",
			Description: shareRecipient + shareCSRFNote + "An embeddable link answers with a session secret (to send in the " +
				"X-Tabularia-Share-Session header). A link with a password checks it (the failures are throttled and lock the link after " +
				"several) and sets the session's cookie; while the password is the temporary one, the session only allows choosing a " +
				"password (`change_password` true). " + shareGone,
			Auth: apidocs.AuthNone, PathTypes: token, Body: sharePasswordIn{}, BodyOptional: true,
			Responses: []apidocs.Resp{
				apidocs.OK(shareSessionOut{}), shareTooLarge(),
				{Code: 401, Description: "Wrong password (`code` «wrong_password»)", Body: shareRefusal{}},
				apidocs.Err(403, "The X-Tabularia-Csrf header is missing"),
				shareUnavailable(),
				{Code: 429, Description: "Too many attempts (`code` «throttled»); Retry-After says when to try again", Body: shareRefusal{}},
			},
		},
		apidocs.Op{
			Method: "POST", Path: "/share/{token}/password", Tag: "share", Summary: "Choose Share Password",
			Description: shareRecipient + shareCSRFNote + "The recipient's own password, after the temporary one: needs the session the " +
				"temporary password opened. It closes that session and opens a viewing one (cookie set). " + shareGone,
			Auth: apidocs.AuthNone, PathTypes: token, Body: sharePasswordIn{}, BodyRequired: []string{"password"},
			Responses: []apidocs.Resp{
				apidocs.NoContent(), shareTooLarge(),
				{Code: 401, Description: "No session of the temporary password (`code` «session»)", Body: shareRefusal{}},
				apidocs.Err(403, "The X-Tabularia-Csrf header is missing"),
				shareUnavailable(),
				{Code: 409, Description: "The password was chosen already (`code` «already_chosen»)", Body: shareRefusal{}},
				{Code: 422, Description: "Not JSON, too weak (`code` «weak_password») or the same as the temporary one (`code` «same_password»)", Body: shareRefusal{}},
			},
		},
		apidocs.Op{
			Method: "GET", Path: "/share/{token}", Tag: "share", Summary: "Get Shared Object",
			Description: shareRecipient + shareSessionNote + "What the page shows: the link's label, downloads and expiry, and the " +
				"object's definition without its sources (only the names of its datasets). " + shareGone,
			Auth: apidocs.AuthNone, PathTypes: token,
			Responses: []apidocs.Resp{apidocs.OK(shareAboutOut{}), shareNeedsSession(), shareUnavailable()},
		},
		apidocs.Op{
			Method: "GET", Path: "/share/{token}/parameters", Tag: "share", Summary: "Get Shared Parameters",
			Description: shareRecipient + shareSessionNote + "The parameters of the report or dashboard, with their choices, as its creator " +
				"would see them. Other query parameters are values already chosen (`name=value`, repeated for several), which narrow the choices of the parameters that depend on them. " + shareGone,
			Auth: apidocs.AuthNone, PathTypes: token,
			Responses: []apidocs.Resp{
				apidocs.OK(apidocs.Raw{"type": "array", "items": apidocs.Raw{"$ref": "#/components/schemas/ParameterOut"}}),
				shareNeedsSession(), shareUnavailable(),
			},
		},
		apidocs.Op{
			Method: "POST", Path: "/share/{token}/data", Tag: "share", Summary: "Get Shared Data",
			Description: shareRecipient + shareSessionNote + shareCSRFNote + "A dashboard's numbers, as its creator would see them " +
				"(the body and the answer are those of POST /dashboards/{dashboard_id}/data). Only for a link to a dashboard. " + shareGone,
			Auth: apidocs.AuthNone, PathTypes: token, Body: apidocs.Raw{"$ref": "#/components/schemas/DataRequest"},
			Responses: []apidocs.Resp{
				apidocs.OK(apidocs.Raw{"$ref": "#/components/schemas/TilesOut"}),
				shareNeedsSession(), apidocs.Err(403, "The X-Tabularia-Csrf header is missing"),
				apidocs.Err(404, "The link is not available, or it is not a link to a dashboard"),
				apidocs.Err(400, "A parameter value is not valid: the detail names it"), shareTooLarge(),
			},
		},
		apidocs.Op{
			Method: "POST", Path: "/share/{token}/render", Tag: "share", Summary: "Render Shared Object",
			Description: shareRecipient + shareSessionNote + shareCSRFNote + "Starts the rendering of a report's pages (`svg`) or of a " +
				"download the link allows (`downloads` of its entry): `format` is needed, and one the link does not allow is a 403; the file is read with GET /share/{token}/exports/{handle}/file. " + shareGone,
			Auth: apidocs.AuthNone, PathTypes: token, Body: shareRenderIn{}, BodyRequired: []string{"format"},
			Responses: []apidocs.Resp{
				apidocs.OK(shareRenderOut{}), shareNeedsSession(), shareNeedsCSRF(), shareUnavailable(), shareTooLarge(),
				apidocs.Err(400, "A parameter value is not valid: the detail names it"),
				apidocs.Err(422, "The body is not a JSON object, or the view's state is too large or malformed"),
				apidocs.Err(503, "The engine is not answering"),
			},
		},
		apidocs.Op{
			Method: "GET", Path: "/share/{token}/exports/{handle}", Tag: "share", Summary: "Get Shared Export Status",
			Description: shareRecipient + shareSessionNote + "How far a rendering started with POST /share/{token}/render is: " +
				"the engine's status of the task, as GET /tasks/exports/{task_id}. The handle belongs to this link alone. " + shareGone,
			Auth: apidocs.AuthNone, PathTypes: tokenHandle,
			Responses: []apidocs.Resp{
				apidocs.OK(apidocs.Raw{"type": "object", "description": "The engine's status of the export task"}),
				shareNeedsSession(), apidocs.Err(404, "The link is not available, or no such export")},
		},
		apidocs.Op{
			Method: "GET", Path: "/share/{token}/exports/{handle}/file", Tag: "share", Summary: "Get Shared Export File",
			Description: shareRecipient + shareSessionNote + "The file of a finished rendering (PDF, XLSX, PNG, or the SVG pages of a report), as the engine sends it. " + shareGone,
			Auth:        apidocs.AuthNone, PathTypes: tokenHandle,
			Responses: []apidocs.Resp{
				{Code: 200, Description: "The file, with the Content-Type the engine sends it with (PDF, XLSX, PNG or SVG)", Media: "*/*", Body: apidocs.Raw{"type": "string", "format": "binary"}},
				shareNeedsSession(), apidocs.Err(404, "The link is not available, or no such export")},
		},
		apidocs.Op{
			Method: "POST", Path: "/share/{token}/comment", Tag: "share", Summary: "Comment Shared Object",
			Description: shareRecipient + shareSessionNote + shareCSRFNote + "The AI comments of the document with these parameter values. " +
				"Each link may ask for a few an hour (the administrator's cap): past it, or with the AI service failing, the last comments " +
				"the link was given are answered, with `stale` true. A document with no comment is a 200 with `available` false. " + shareGone,
			Auth: apidocs.AuthNone, PathTypes: token, Body: shareCommentIn{},
			Responses: []apidocs.Resp{
				apidocs.OK(shareCommentOut{}), shareNeedsSession(), apidocs.Err(403, "The X-Tabularia-Csrf header is missing"),
				shareUnavailable(), shareTooLarge(), apidocs.Err(400, "A parameter value is not valid: the detail names it"),
				apidocs.Err(422, "The body is not a JSON object"),
			},
		},
	)
}
