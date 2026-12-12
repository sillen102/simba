package simba

import "context"

// Run exposes run to the external tests.
func (a *Application) Run(ctx context.Context) { a.run(ctx) }
