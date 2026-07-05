package configoverlay

import (
	"context"

	"f2bui/internal/command"
)

type CommandApplier struct {
	Runner command.Runner
}

func (a CommandApplier) Validate(ctx context.Context, _ string) error {
	_, err := a.Runner.Run(ctx, "fail2ban-client", "-t")
	return err
}

func (a CommandApplier) Reload(ctx context.Context) error {
	_, err := a.Runner.Run(ctx, "fail2ban-client", "reload")
	return err
}

func (a CommandApplier) Verify(ctx context.Context) error {
	_, err := a.Runner.Run(ctx, "fail2ban-client", "status")
	return err
}
