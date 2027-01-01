package web

import (
	"time"

	"github.com/dmikalova/mklv-ui/layout"
	"github.com/dmikalova/mklv-ui/legal"
)

const (
	contactEmail = "support@mklv.tech"
	themeCookie  = "mklv-theme"
)

// legalPages is the privacy policy and the terms of use of all the mklv.tech
// sites. The legal package of mklv-ui has the common text. Keep it true:
// change it in the same change as a new cookie, a new storage key or new
// server data on any site (project-standards ADR 0012).
var legalPages = must(legal.New(legal.Config{
	Name:    string(Domain),
	Changed: time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC),
	Sites:   []string{string(Domain), "Tasks", "Vex"},
	Intro: "One person makes and runs these sites. Anyone can make an account, but an " +
		"account alone gives no access to Tasks.",
	Home:  layout.Link{URL: "/", Label: "All mklv.tech sites"},
	Email: contactEmail,

	ThemeCookie: themeCookie,
	Storage: []legal.Item{
		{
			Name: "Vex:",
			Text: "the match that you play, so that you can continue it later. If a match cannot " +
				"load, a copy of it stays there. The browser also keeps a copy of the files of " +
				"the game in its cache.",
		},
		{
			Name: "mklv.tech, Tasks and the accounts, after you sign in:",
			Text: "your site roles, also in `mk-account`, so that a page can show the links that " +
				"you can use.",
		},
	},
	Server: []legal.Item{
		{
			Name: "Tasks:",
			Text: "projects, tasks, notes, links to the work, and the cost of the agents that did " +
				"it. Only the maintainer, the agents of the maintainer, and people with the site " +
				"role for Tasks see them. They hold no account ID, so the download and the delete " +
				"of an account do not include them.",
		},
		{
			Name: "Vex:",
			Text: "nothing about you or your matches, apart from the request logs and the rate limits.",
		},
		{
			Name: "Support email.",
			Text: "An email to " + contactEmail + " goes to a private inbox in the account " +
				"database, with your email address. Only the maintainer reads it. Amazon SES " +
				"receives the email and keeps a copy in Amazon S3 for one year. The maintainer " +
				"gets a notice in a private Discord channel with the title of the message, but " +
				"not the text or your address. We delete a message one year after we finish with it.",
		},
	},
	Accounts: accounts(),
	Companies: "The avatar images come from our Google Cloud Storage bucket, so Google gets the " +
		"request of each image. The account data and the data of Tasks are in Postgres at " +
		"Supabase. Amazon and Discord get the support email as described above.",
}))

func accounts() *legal.Accounts {
	return &legal.Accounts{
		Host:         "login.mklv.tech",
		Page:         Domain.LoginURL() + "/account",
		CookiePrefix: Domain.CookiePrefix(),
		Avatar:       "card art avatar",
		Role:         "the role that opens Tasks",
		Items: []legal.Item{
			personalTokens(),
			{Text: "What you save in the account on another site that uses it, such as your " +
				"settings there. The mklv.tech sites do not use it. The data download has it."},
		},
		SiteData:  "the data that other sites with the same accounts keep for you",
		Elsewhere: true,
	}
}

// personalTokens tells what the login service keeps for a personal token
// (login ADR 0009). Do not publish it before the login service has the tokens.
func personalTokens() legal.Item {
	return legal.Item{
		Text: "Your personal tokens, if you make one for a program. For each token: its name, " +
			"its scope (what the program can use), when you made it, when it was last used, " +
			"and its end date if it has one. We keep the token itself only as a one-way hash. " +
			"You can revoke a token on your account page at any time. The access of a program " +
			"can go on for up to 15 minutes after that. We delete an expired token after 30 " +
			"days. A token without an end date stays until you revoke it, sign out everywhere " +
			"or delete your account. The data download has this list, without the tokens themselves.",
	}
}
