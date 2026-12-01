package confluence

import (
	"context"
	"net/http"
	"net/url"
)

// Restrictions is one page's read and update restrictions.
type Restrictions struct {
	Read   RestrictionSet `json:"read"`
	Update RestrictionSet `json:"update"`
}

// RestrictionSet lists who may perform one operation; an empty set allows everyone.
type RestrictionSet struct {
	Users  []string `json:"users"`
	Groups []string `json:"groups"`
}

// expandRestrictions asks for the user and group lists instead of their sizes.
const expandRestrictions = "restrictions.user,restrictions.group"

// restrictionRow is one operation inside the byOperation answer.
type restrictionRow struct {
	Operation    string `json:"operation"`
	Restrictions struct {
		User  restrictionNames `json:"user"`
		Group restrictionNames `json:"group"`
	} `json:"restrictions"`
}

// restrictionNames is the {results:[{name}]} list one restriction carries.
type restrictionNames struct {
	Results []struct {
		Name string `json:"name"`
	} `json:"results"`
}

// names flattens a restriction list into the CLI-facing names.
func (n restrictionNames) names() []string {
	out := make([]string, len(n.Results))
	for i, entry := range n.Results {
		out[i] = entry.Name
	}
	return out
}

// restrictionName is the {name} shape restrictions carry.
type restrictionName struct {
	Name string `json:"name"`
}

// restrictionBody is the PUT payload of one operation; empty arrays clear it.
type restrictionBody struct {
	User  []restrictionName `json:"user"`
	Group []restrictionName `json:"group"`
}

// restrictionPayload builds one operation's payload, always non-nil so an empty set clears it.
func restrictionPayload(set RestrictionSet) restrictionBody {
	body := restrictionBody{
		User:  make([]restrictionName, 0, len(set.Users)),
		Group: make([]restrictionName, 0, len(set.Groups)),
	}
	for _, name := range set.Users {
		body.User = append(body.User, restrictionName{Name: name})
	}
	for _, name := range set.Groups {
		body.Group = append(body.Group, restrictionName{Name: name})
	}
	return body
}

// Restrictions reads the read and update restrictions of one page.
func (c *Client) Restrictions(ctx context.Context, id string) (Restrictions, error) {
	rows, err := fetchJSON[rawPage[restrictionRow]](ctx, c, "/content/"+id+"/restriction/byOperation",
		url.Values{"expand": {expandRestrictions}})
	if err != nil {
		return Restrictions{}, err
	}
	var out Restrictions
	for _, row := range rows.Results {
		set := RestrictionSet{Users: row.Restrictions.User.names(), Groups: row.Restrictions.Group.names()}
		switch row.Operation {
		case "read":
			out.Read = set
		case "update":
			out.Update = set
		}
	}
	return out, nil
}

// SetRestrictions replaces both operations, then reports what the server stored.
func (c *Client) SetRestrictions(ctx context.Context, id string, r Restrictions) (Restrictions, error) {
	operations := []struct {
		name string
		set  RestrictionSet
	}{{"read", r.Read}, {"update", r.Update}}
	for _, operation := range operations {
		path := "/content/" + id + "/restriction/byOperation/" + operation.name
		if _, err := c.Do(ctx, http.MethodPut, path, nil, restrictionPayload(operation.set)); err != nil {
			return Restrictions{}, err
		}
	}
	return c.Restrictions(ctx, id)
}

// SetRestrictionsDry previews the read PUT; one DryRun cannot carry both operations.
func (c *Client) SetRestrictionsDry(ctx context.Context, id string, r Restrictions) (*DryRun, error) {
	if !c.DryRunEnabled() {
		_, err := c.SetRestrictions(ctx, id, r)
		return nil, err
	}
	path := "/content/" + id + "/restriction/byOperation/read"
	return c.DoDry(ctx, http.MethodPut, path, nil, restrictionPayload(r.Read))
}
