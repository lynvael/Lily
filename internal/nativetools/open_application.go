package nativetools

import (
	"context"
	"encoding/json"

	"github.com/lynvael/Lily/internal/tools"
)

var supportedApplications = []string{
	"notepad",
	"calculator",
	"explorer",
	"paint",
	"settings",
}

type openApplicationTool struct {
	launcher ApplicationLauncher
}

func newOpenApplicationTool(launcher ApplicationLauncher) *openApplicationTool {
	return &openApplicationTool{launcher: launcher}
}

func (t *openApplicationTool) definition() tools.Definition {
	return tools.Definition{
		Name: "open_application",
		Description: "Open a fixed allowlisted desktop application without arguments. Supported " +
			"ids: notepad, calculator, explorer, paint, settings.",
		Parameters: json.RawMessage(`{"type":"object","properties":{"app":{"type":"string",` +
			`"enum":["notepad","calculator","explorer","paint","settings"],` +
			`"description":"Fixed application id"}},"required":["app"],"additionalProperties":false}`),
		Metadata: nativeMetadata("Open application", "app-window"),
	}
}

type applicationArguments struct {
	App string `json:"app"`
}

type applicationResult struct {
	App      string `json:"app"`
	Launched bool   `json:"launched"`
}

func (t *openApplicationTool) execute(ctx context.Context, raw string) (any, error) {
	var args applicationArguments
	if err := decodeArguments(raw, &args); err != nil {
		return nil, err
	}
	if !isSupportedApplication(args.App) {
		return nil, errUnsupportedApplication
	}
	if err := t.launcher.Launch(ctx, args.App); err != nil {
		if cancelled(ctx, err) {
			return nil, errOperationCancelled
		}
		return nil, errLaunchFailed
	}
	return applicationResult{App: args.App, Launched: true}, nil
}

func isSupportedApplication(app string) bool {
	for _, supported := range supportedApplications {
		if app == supported {
			return true
		}
	}
	return false
}
