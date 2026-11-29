package jellyfinapp

import (
	"errors"

	gogui "github.com/go-gui-org/go-gui/gui"

	"github.com/ygelfand/libcountertop/pkg/display/icons"
	"github.com/ygelfand/libcountertop/pkg/display/style"
	"github.com/ygelfand/libcountertop/pkg/display/widgets"
	"github.com/ygelfand/libcountertop/pkg/media/jellyfin"
	"github.com/ygelfand/libcountertop/pkg/say"
)

// quickConnectPage is where the Jellyfin web app approves a Quick Connect code.
const quickConnectPage = "/web/#/quickconnect"

func (a *App) mark() gogui.View {
	side := style.Reach() * 1.6
	return gogui.Svg(gogui.SvgCfg{
		ID: "jellyfin-mark", SvgData: icons.Jellyfin, Width: side, Height: side,
	})
}

func (a *App) noServer(w *gogui.Window) gogui.View {
	return a.o.UI.SignIn(w, widgets.SignIn{
		Mark:  a.mark(),
		Title: say.T("jellyfin.signin.title"),
		Note:  say.T("jellyfin.signin.noserver"),
		Actions: []widgets.SignInAction{{
			ID: "jellyfin-settings", Label: say.T("jellyfin.signin.settings"), Primary: true,
			Do: func() { a.o.Shell.Push(a.Page()) },
		}},
	})
}

func (a *App) signedOut(w *gogui.Window) gogui.View {
	return a.o.UI.SignIn(w, widgets.SignIn{
		Mark:  a.mark(),
		Title: say.T("jellyfin.signin.title"),
		Note:  say.T("jellyfin.signin.hint"),
		Actions: []widgets.SignInAction{
			{
				ID: "jellyfin-signin", Label: say.T("jellyfin.signin"), Primary: true,
				Do: a.o.Jellyfin.SignIn,
			},
			{
				ID: "jellyfin-settings", Label: say.T("jellyfin.signin.settings"),
				Do: func() { a.o.Shell.Push(a.Page()) },
			},
		},
	})
}

func (a *App) signing(w *gogui.Window) gogui.View {
	code, asking, problem := a.o.Jellyfin.Code()
	page := widgets.SignIn{Mark: a.mark(), Title: say.T("jellyfin.signin.title")}
	switch {
	case asking:
		page.Note = say.T("jellyfin.asking")
	case problem != nil:
		page.Note = say.T("jellyfin.signin.failed")
		switch {
		case errors.Is(problem, jellyfin.ErrExpired):
			page.Note = say.T("jellyfin.signin.expired")
		case errors.Is(problem, jellyfin.ErrDisabled):
			page.Note = say.T("jellyfin.signin.disabled")
		}
		page.Actions = append(page.Actions, widgets.SignInAction{
			ID: "jellyfin-signin-again", Label: say.T("jellyfin.signin.again"), Primary: true,
			Do: a.o.Jellyfin.SignIn,
		})
	default:
		page.Go = say.T("jellyfin.signin.go")
		page.Site = say.T("jellyfin.signin.where")
		page.Enter = say.T("jellyfin.signin.enter")
		page.Code, page.Waiting = code.Code, say.T("jellyfin.signin.waiting")
		if base, err := jellyfin.Base(a.o.Jellyfin.ServerAddress()); err == nil {
			page.Link = base + quickConnectPage
		}
	}
	page.Actions = append(page.Actions, widgets.SignInAction{
		ID: "jellyfin-signin-cancel", Label: say.T("common.actions.cancel"),
		Do: a.o.Jellyfin.CancelSignIn,
	})
	return a.o.UI.SignIn(w, page)
}

func (a *App) trouble(text string) gogui.View {
	return centered(
		wrap(text, widgets.Secondary()),
		gogui.Row(gogui.ContainerCfg{
			Sizing: gogui.FitFit, Padding: gogui.NoPadding, Spacing: gogui.SpacingMedium,
			Content: []gogui.View{
				a.chip(
					"jellyfin-retry",
					"mdi:refresh",
					say.T("common.actions.retry"),
					true,
					a.o.Jellyfin.Open,
				),
				a.chip("jellyfin-signout", "mdi:logout", say.T("jellyfin.signout"), false,
					a.o.Jellyfin.SignOut),
			},
		}),
	)
}

func centered(views ...gogui.View) gogui.View {
	return gogui.Column(gogui.ContainerCfg{
		Sizing: gogui.FillFill, Padding: gogui.PaddingLarge, Spacing: gogui.SpacingLarge,
		HAlign: gogui.HAlignCenter, VAlign: gogui.VAlignMiddle, Content: views,
	})
}
