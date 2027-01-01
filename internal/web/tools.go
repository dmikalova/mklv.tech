package web

import "github.com/dmikalova/login/client"

// Tool is a site of mklv.tech behind a role.
type Tool struct {
	Name string
	URL  string
	Text string
	role string
}

var tools = []Tool{
	{
		Name: "Tasks",
		URL:  "https://tasks.mklv.tech",
		Text: "The projects and their tasks",
		role: client.RoleTasksUser,
	},
}

// HomeView is the state of the home page.
type HomeView struct {
	SignedIn bool
	// SignIn is the sign-in page that comes back to the home page.
	SignIn string
	Tools  []Tool
}

// NewHomeView returns the home page of a user, or of nobody for nil. An admin
// has every role of mklv.tech in the token, so the admin flag does not count.
func NewHomeView(u *client.User, signIn string) HomeView {
	v := HomeView{SignedIn: u != nil, SignIn: signIn}

	for _, t := range tools {
		if u.HasRole(t.role) {
			v.Tools = append(v.Tools, t)
		}
	}

	return v
}
