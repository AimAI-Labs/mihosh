#!/usr/bin/env bash
set -euo pipefail

go test ./internal ./internal/bootstrap ./internal/infrastructure/{api,config,profile,sync} ./internal/ui/tui/features/logs ./pkg/...
go test ./internal/app/service -run 'Test(UpdateSelectsExactVerifiedReleaseAsset|ApplyReleaseUpdate|RestoreBundle|SyncService|SyncExportAndPush|ProfileServiceRetries|LocalExternal|ActivateRemote|ActivateRefreshesChangedSource|ActivateLoadsChangedLocalSource|BatchStopsClaiming|OversizedRemoteSubscription|MacOSManagedEntryPoints)'
go test ./internal/infrastructure/host -run '^TestGracefulCancelSendsSIGTERM$'
go test ./internal/cli -run '^TestSyncCLI'
go test ./internal/ui/tui -run 'Test(ActivationMetadataFailureNotice|TargetChangeInvalidates|SlowControllerDiscovery|QueuedWebSocketMessage|WebSocketLogBurst|WSInbox)'
bash scripts/test-install.sh
