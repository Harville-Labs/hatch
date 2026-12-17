# AGENTS.md

hatch gives AI agents whole computers on Kubernetes: persistent workspaces that agent apps reach over SSH. An sshpiper gateway plugin wakes agent-sandbox `Sandbox` pods and pipes SSH to them.

## Commands

```sh
scripts/check.sh                      # what CI's check job runs; run before every commit
go test ./internal/gateway/ -run Wake # one package or test
scripts/generate.sh                   # regenerate charts/hatch/crds after changing api/
scripts/check-rbac.sh --update        # accept an intended change to the chart's Kubernetes grants
scripts/workspace-smoke.sh            # build the workspace image and test SSH, PATH, Remote Control and logins in it (needs Docker)
test/e2e/run.sh                       # kind cluster + agent-sandbox + chart end to end (needs Docker, kind, kubectl, helm, jq)
HATCH_E2E_KEEP=1 test/e2e/run.sh      # same, and keep the kind cluster
docker buildx bake --load [gateway]   # build every image, or one, from docker-bake.hcl
scripts/diagrams.sh                   # render docs/assets/diagrams/*.excalidraw to .svg
scripts/release.sh chart|notes v0.1.0 # package the chart or print a release's notes, as the release job does
uv run --group docs zensical serve    # preview the docs at http://localhost:8000
```

The gateway and the API need a cluster (the agent-sandbox API and the `User` CRD). Run them through `test/e2e/run.sh`, never against a real cluster. Run the e2e test when you change the gateway, the API, the idler, the chart, the images or `examples/`.

## Layout

| Path | Owns |
|---|---|
| `api/v1alpha1/` | The `User` type; kubebuilder markers generate its CRD. No logic. |
| `cmd/` | Flags, environment, files and wiring for each binary. The only code that reads the environment. No logic. |
| `internal/workspace/` | Pure login rules: usernames, `Decide`, keys, `Grants`. |
| `internal/control/` | Pure MCP tool rules: inputs, sizes, quota (`Admit`), rendering workspaces, build and login Jobs, views. |
| `internal/sandbox/` | The Kubernetes adapter behind the `Fleet`, `Builds`, `IdleFleet` and `LoginPods` interfaces. Makes no login, ownership or quota decision. |
| `internal/api/` | The hatch API: `Service`, the MCP tools over SSH and HTTP, and the web app's routes (`Web`). |
| `internal/gateway/` | The sshpiper plugin: login flow, waking, session revocation. |
| `internal/idle/`, `internal/idler/`, `internal/activity/` | Pure idle rules, the idler's rounds, and the in-workspace reporter. |
| `internal/login/` | `hatch-login`, the harness and forge tables, and a workspace's sign-in server. |
| `internal/screen/`, `internal/computer/` | The desktop's screenshots and stream, and the computer-use MCP server. |
| `internal/telemetry/` | Logs, the metrics registry and probe server. Each component defines its own metrics. |
| `web/` | The SvelteKit web app. Holds no secrets and makes no ownership, quota or validation decision: the API does. |
| `images/<name>/` | One Dockerfile per image in `docker-bake.hcl`. The workspace image bakes in no sshd config, host key, `sudo` or agent CLI: CLIs install into the home volume. |
| `charts/hatch/` | The chart. `crds/` is generated from `api/`. Helm can't write OpenSSH keys, so `scripts/create-keys.sh` makes the key Secrets. |
| `test/e2e/`, `test/prometheus/` | The kind end-to-end test, one `prove_*` script per area, and the alert rule tests. Touches only its own kind cluster. |
| `docs/` | User, operator and security docs, built strictly by `scripts/check.sh`. Document only what the code, chart or e2e test has. |
| `CHANGELOG.md` | Keep a Changelog. A user-visible change adds a line under `## [Unreleased]`; a break of values, the CRD or a client starts with **Breaking:**. Never rewrite a released section. |

## Rules

Each rule names what enforces it. If your change breaks one, change the rule and its enforcer in the same pull request.

| Rule | Enforced by |
|---|---|
| Logins use public keys only; the plugin registers no password, keyboard-interactive or none callback, even for debugging. | `TestPluginOffersPublicKeyAuthOnlyAndVerifiesHostKeys` |
| A login is refused before anything wakes unless the Sandbox is a labeled workspace whose owner `User` holds the key. A key line with options never authorizes. | `TestDecide`, `TestObserveOwner`, `TestParseKeys`, `TestConnectRefusesWithoutWaking`, `TestUserSSHKeyPattern` |
| A suspended workspace wakes only on the second consecutive offer of one user and key, which sshpiperd makes only after a signature. Don't relax this for clients that offer several keys: an attacker can interleave keys the same way. Recheck sshpiperd's key cache when you bump it. | `TestDecide`, `TestConnectWakesOnlyAfterTheSameKeyIsOfferedTwiceInARow` |
| A User changes only their own `spec.sshKeys` and `spec.computers`, through the API, with a patch that tests `resourceVersion`. The gateway writes only `users/status`. | `TestParseKeyLine`, `TestAddKey`, `TestRemoveKey`, `TestTheAPIAddsKeysByTheCRDsPatternAndLength`, `TestTheAPIsUserPolicyKeepsEverySpecFieldButTheKeys`, `TestSetSSHKeysChangesOnlyTheKeysOfAnUnchangedUser`, `TestAUserAddsAndRemovesOnlyTheirOwnKeys`, `TestAKeyWithOptionsIsRefused` |
| Quota is enforced by the API, never the gateway, and `get_quota`, `Admit` and `hatch_quota_used` sum usage alike. | `TestAdmit`, `TestCreateRefusesWhatTheCallerMayNotHave`, `TestGetQuotaReportsWhatAdmitCounts`, `TestCensusCountsUsageAsAdmitDoesAndOwnersOnlyByUser` |
| The username `hatch` reaches the API as the key's owner, or as `<owner>/<workspace>` for a workspace's MCP key; no workspace may take the name. | `TestConnectRoutesTheReservedUserToTheAPIAsTheKeysOwner`, `TestConnectRoutesAWorkspacesMCPKeyToTheAPIAsItsOwnerFromThatWorkspace`, `TestKeyCaller`, `TestParseCallerReadsWhatStringWrites`, `TestParseCreate` |
| A workspace's MCP key opens no sshd, is mounted only in its own workspace, and can't delete that workspace. | `TestConnectRefusesAWorkspacesMCPKeyForEveryWorkspaceLogin`, `TestAWorkspaceMountsOnlyItsOwnMCPKey`, `TestCreateMintsAKeyOnlyTheNewWorkspaceMounts`, `TestAWorkspaceKeyActsAsItsOwnerButCantDeleteItsOwnWorkspace` |
| The API accepts only the gateway's key and serves only MCP; the gateway pins the API's host key. | `TestOnlyTheGatewayKeyMayConnect`, `TestACommandIsRefused`, `TestVerifyHostKeyPinsTheAPIToItsConfiguredKey` |
| HTTP MCP, `/api` bearer tokens and web sign-in all act as the one User an identity maps to, through one `identify`, and refuse everything else with the same 401. hatch issues no tokens. | `TestHTTPRefusesEveryBadTokenAlike`, `TestHTTPActsAsTheUserTheTokenMapsTo`, `TestIdentityOwner`, `TestABearerTokenFromMCPsAudienceDrivesTheWorkspaces`, `TestABearerTokenForAnUnmappedIdentityGets401`, `TestWebSignInActsAsTheUserTheIdentityMapsTo`, `TestWebRefusesASignInNoSingleUserMaps`, `TestWebRefusesACallbackFromAnotherSignIn` |
| The HTTP server never logs a token or cookie, and logs refusals only at debug. Bodies stop at 1 MiB. | Review of `internal/api/httpserver.go` and `web.go`; `TestHTTPRefusesABodyOverTheLimit` |
| Web cookies are sealed and bound to their name; web writes pass `http.CrossOriginProtection` and call the same `Service` methods as the MCP tools. | `TestWebRefusesATamperedOrForeignCookie`, `TestWebRefreshesAnExpiredIDTokenOnce`, `TestWebRefusesACrossOriginWrite`, `TestWebActsOnlyOnTheCallersWorkspaces`, `TestWebCreateIsRefusedOverQuotaAsMCPIs` |
| Every tool acts only on the caller's workspaces and reports another User's as missing. | `TestAnotherUsersWorkspaceIsInvisible` |
| Only `api.operators` reach `/api/admin`; each operator action is logged; operator views never return a key, identity or credential. | `TestOnlyAnOperatorSeesEveryWorkspaceAndUser`, `TestAnOperatorSleepsWakesAndDeletesAnotherUsersWorkspaceAndEachActionIsAudited`, `TestARefusedOperatorActionIsAuditedAndChangesNothing`, `TestTheOperatorViewNeverReturnsASecret`, `TestFleetUsersCountsUsageAsAdmitDoesAndShowsNoKey`, `TestFleetWorkspacesShowsEveryOwnersWorkspaceWithoutItsKeys` |
| Sizes set requests and limits; GPU sizes run under their RuntimeClass and count against `spec.quota.gpu`; Docker runs only in a VM runtime. | `TestEverySizeSetsTheWorkspacesRequestsAndLimits`, `TestParseConfigRefusesSettingsTheAPICantUse`, `TestAGPUSizeRequestsItsGPUsUnderItsRuntimeClass`, `TestResizingAwayFromAGPUSizeDropsTheGPUAndItsRuntimeClass`, `TestParseConfigRefusesGPUSizesItCantRun`, `TestAGPUWorkspaceCountsAgainstTheGPUQuota`, `TestDockerRunsOnlyWhereAdmissionAllowsItsPrivilege`, `TestDockerIsRefusedOnAGPUSizeThatRunsOnTheNodesKernel` |
| A workspace's `arch` is set only at create and refused before anything is made when no node can take it. | `TestParseArch`, `TestAnArchPinsTheWorkspacePodToNodesOfThatArch`, `TestAvailableListsOnlyArchesWithANodeThatCanTakeAWorkspace`, `TestAvailableHonorsTheTemplatesTolerationsAndNodeSelector`, `TestACreatePinnedToAnArchWithoutNodesIsRefusedBeforeASandboxExists` |
| `examples/workspace*.yaml` are what the API renders from the chart's template. | `TestExampleWorkspacesMatchTheChartTemplate` |
| A User's credentials (`hatch-env-<user>`) reach only their own workspaces; the API answers names, never values. | `TestAWorkspaceMountsOnlyItsOwnersEnvironmentSecret`, `TestParseEnvSet`, `TestParseEnvSetBoundsTheValue`, `TestSetEnvCreatesTheOwnersSecretAndAnswersOnlyNames`, `TestEnvValuesAreNeverReturnedByAnyRoute`, `TestAnEnvNameHatchReservesIsRefused` |
| Shared logins bind by `subPath` from the owner's `hatch-login-<user>` claim. Never copy a login: a refresh spends the token the copies hold. The file keeps its inode, so logout truncates it. | `TestAWorkspaceBindsEachSharedLoginFromItsOwnersVolume`, `TestApplyAddsLoginsOnceFollowsTheImageAndRemovesThemWhenTurnedOff`, `TestTheLoginInitCreatesTheFilesAndMovesAnExistingLoginToTheVolume`, `TestCreateMakesTheCallersLoginClaimOnce`, `TestCreateKeepsAnExistingLoginClaim`, `TestUpdateGivesAnExistingWorkspaceTheSharedLogin`, `TestLoginVolumeClaimIsReadWriteManyAndDiesWithItsUser`, `TestParseConfigRefusesLoginsWithoutAStorageClass`, `TestLogoutEmptiesTheFileInPlace`, `TestLogoutEmptiesTheLoginWithALogoutPod` |
| The gateway, API and idler hold only the grants in `test/rbac.golden.yaml`; workspaces get no Kubernetes credentials. | `scripts/check-rbac.sh` |
| Workspace logs come only from the caller's own pod, bounded in lines, bytes and time. | `TestWebLogsAreTheOwnersOnly`, `TestLogSourcesAreTheContainersOfTheWorkspacesOwnPod`, `TestParseLogs` |
| Usernames are DNS-1123 labels before any API call; waits stop at `HATCH_WAKE_TIMEOUT`. | `TestParseName`, `TestAwait*`, `TestConnectTimesOutWhenWorkspaceNeverBecomesReady` |
| Each workspace's host key is pinned on first login and required after. | `TestCheckHostKey`, `TestVerifyHostKeyPinsTheFirstKeyAndThenRequiresIt`, `TestPinHostKeyNeverReplacesAPin` |
| The gateway image outlasts a wake, drops the hostkeys message and serves sshpiperd's admin API on loopback only. | `TestTheGatewayImageOutlastsAWakeAndKeepsItsAdminAPIOnLoopback` |
| Workspace network and admission isolation, Docker and desktop sidecars, `authorized_keys` by `subPath`, metrics ports. | `test/e2e/isolation.sh`, `docker.sh`, `desktop.sh`, `models.sh`, `metrics.sh` |
| The API treats every workspace, login pod, screenshot and report answer as hostile: short timeouts, small bodies, no redirects or proxy. | `TestHTTPScreensRefusesHostileAnswers`, `TestHTTPLoginAgentRefusesHostileAnswers`, `TestHTTPSignInAgentRefusesHostileAnswers`, `TestHTTPProbeRefusesHostileAnswers` |
| Desktop streams reach only the owner's desktop, carry no credentials and are bounded per User. | `TestDesktopAddsTheDisplayAndSharesItsSocketWithTheWorkspace`, `TestDesktopStreamReachesOnlyTheOwnersDesktopWithNoCredentials`, `TestDesktopStreamRefusesAnAnswerThatIsNoWebSocket`, `TestDesktopStreamsPerUserAreBounded`, `TestVNCPassesTheWebSocketToWebsockify` |
| `wait_workspace` calls are bounded per User and free their slot however they end. | `TestAWaitOverTheUsersLimitIsRefusedAtOnceAndACancelledWaitFreesItsSlot`, `TestAWaitFreesItsSlotWhenItTimesOutIsReadyOrFails` |
| `build_image` builds only on `images.buildBase`; build pods are isolated like workspaces; workspaces run only allowed images or the caller's own digest-pinned builds. | `TestParseBuildRefusesADockerfileNotBuiltOnTheBase`, `TestBuildJobIsIsolatedLikeAWorkspace`, `TestABuiltImageIsAllowedAndPulledWithThePushSecret`, `TestOnlyTheCallersOwnBuildsPinnedByDigestAreAllowed` |
| Idleness: a workspace is busy while any process but PID 1, the reporter and sshd's listener lives; Remote Control, a bad report or `idle-timeout: never` keeps it awake; a report suspends only its own workspace. | `TestBusy`, `TestTrackerIdleTimeResetsWhileAProcessRuns`, `TestLimit`, `TestRound`, `TestIdleFleetWorkspaces`, `TestRoundRecordsRemoteControlStatus` |
| Remote Control lives in the Sandbox annotation and `HATCH_REMOTE_CONTROL` together; the supervisor's harnesses match the API's, in order. | `TestRenderRecordsRemoteControlInTheAnnotationAndTheWorkspaceEnvironment`, `TestApplyTurnsRemoteControlOnChangesItAndTurnsItOff`, `TestRemoteControlIsSetShownAndTurnedOffThroughTheTools`, `TestRemoteControlStatusKeepsOnlyTheWorkspacesHarnessesInKnownStates`, `TestViewShowsTheRemoteControlStatusOfTheWorkspacesOwnHarnesses`, `TestTheSupervisorRunsExactlyTheHarnessesTheAPIAccepts`, `TestTheToolSchemasNameEveryHarness`, `TestOnlyAHarnessWithASharedLoginIsShareable`, `TestAConnectedHarnessReportsTheLinkAndNameItsSupervisorFound`, `TestParseHarnessStatusDropsALinkNameOrStateItDoesntTrustAndKeepsTheRest` |
| A login code, pairing link or forge token is never logged, counted, stored or returned to anyone but the owner. | `TestALoginJobIsIsolatedLikeAWorkspaceAndBindsOnlyItsOwnersLogin`, `TestALoginActsOnlyOnTheCallersOwnLoginPod`, `TestABrowserLogsInThroughALoginPodAndTheCodeIsNeverLoggedOrReturned`, `TestARefusedCodeFailsWithTheCLIsMessageAndNeverTheCode`, `TestHandlerServesOnlyTheTokensHolder`, `TestAPairingLinkGoesOnlyToTheOwnerUncachedAndIsNeverLogged`, `TestAHostileWorkspacesPairingIsRefusedWithoutRepeatingIt`, `TestAGitLabTokenLinksThroughTheLoginPodAndIsNeverLoggedOrReturned`, `TestAGitHubLinkShowsTheDeviceCodeOnlyToTheOwnerAndRecordsTheAccountAndHost` |
| A workspace's sign-in server answers only its token's holder and its own harnesses; hatch never claims a sign-in it can't check. | `TestTheWorkspaceServesOnlyTheTokensHolderAndItsOwnHarnesses`, `TestASignInOverSSHShowsWithoutHatchRunningIt`, `TestASignInTokenComesWithRemoteControlAndOutlivesUpdates`, `TestASignInRunsInTheOwnersWorkspaceWithItsTokenAndSeesSSHLogins`, `TestAHostileSignInServerNeverGetsTheCodeBackOrLogged`, `TestALoginOverSSHEndsAWebSignInStillWaiting`, `TestRetryInstallAsksOnlyASupervisorThatGaveUpToTryAgain`, `TestAFailedInstallStopsWaitAndRetryInstallStartsItAgain`, `TestTheSignInServerPairsOpenCodeFreshForTheTokensHolderOnlyWithNoStore`, `TestPairingIsRefusedUntilOpenCodeIsConnectedOnItsRelay`, `TestPairingSendsOpenCodesPasswordOnlyToLoopback`, `TestParsePairingKeepsOnlyAOneTimeLinkThatExpiresSoon`, `TestCheckReadsTheWorkspacesOwnLogin` |
| Forges link with tokens that never refresh, so one shared copy stays valid; `git_logins` never starts a sign-in. | `TestEachForgeLinksWithItsOwnScopesAndUnlinksItsHost`, `TestParseHostTakesAHostnameOrTheForgesDefault`, `TestAnAgentLearnsOnlyWhetherEachForgeIsLinkedAndNeverStartsASignIn`, `TestParseStatusRefusesAnAccountThatIsntAUsername` |
| The Remote Control supervisor, `profile.sh` and the workspace sshd behave as the smoke test proves. | `scripts/workspace-smoke.sh` |
| Computer keys expire (30 days by default, 90 at most); an open session ends within about a minute once its key stops logging in as it did; last use is recorded at most hourly. Recheck sshpiperd's admin API when you bump it. | `TestConnectingAComputerAddsItsKeyWithAnExpiry`, `TestReconnectingAComputerReplacesItsKeyInsteadOfAddingOne`, `TestAnExpiredComputersKeyCantLogInAndGoesAtTheNextConnect`, `TestConnectRefusesAKeyAddedWithoutAnExpiryAndABadName`, `TestAnExpiredComputersKeyOpensNoWorkspace`, `TestAWorkspaceSessionConnectsComputersOnlyWhenTheChartAllowsIt`, `TestEndRevokedClosesOnlyTheSessionsOfTheRevokedKey`, `TestASessionWhosePipeEndedIsNeverKilled`, `TestALoginNeverPipedIsNeverKilled`, `TestGrantsAllowASessionOnlyWhileItsKeySpeaksForWhomItDid`, `TestUseIsRecordedAtMostOncePerInterval`, `TestUsePatchRecordsTheKeyAndForgetsRemovedOnes`, `TestRecordUseWritesTheStatusAtMostHourlyAndForgetsRemovedKeys`, `TestAKeysUseIsRecordedOnItsUserAtMostOnceAnHour`, `TestAWorkspacesMCPKeyRecordsNoUse`, `TestTheKeyListShowsWhenEachKeyLastLoggedIn` |
| Metric labels never hold a key, token, address, argument or workspace content; the chart's dashboard and alerts use only exported metrics. | `TestToolCallsAreCountedByToolAndResult`, `TestConnectCountsRefusalsByReasonAndLoginsByTarget`, `TestTheChartsDashboardAndAlertsUseOnlyMetricsHatchExports` |
| The chart refuses unsafe or incomplete values (runc, GPU runtimes, web without HTTP, logins without storage, model endpoints without ports) and never puts `+` build metadata in a label. | `_helpers.tpl`; `scripts/check.sh` |
| `computer` passes xdotool only key names, numbers and `--`-guarded text. | `TestPlanRefusesBadArguments`, `TestEveryActionPlansTheInputItNeeds` |
| Package boundaries hold: pure packages import no Kubernetes, sshpiper, `os` or `net`; Kubernetes clients only behind interfaces; test doubles never ship; only `cmd/` reads the environment. | depguard and forbidigo in `.golangci.yml` |
| A lint suppression names its linter and its reason. Build the agent-sandbox fake with `fake.NewSimpleClientset`. | nolintlint and forbidigo in `.golangci.yml`; `scripts/check.sh` for shellcheck |
| CRDs match `api/`; diagrams match their source; actions and base images are pinned by digest; no known vulnerability; a packaged chart names only its release's images. | `scripts/check.sh` |
| Images, the chart and releases publish only from `main` or a `v*` tag, after smoke and e2e pass, signed with an SBOM and provenance. | CI `publish` and `release` jobs |

## Judgment

- Don't fork agent-sandbox or sshpiper. Use their published APIs and send upstream what hatch needs.
- `SSHPIPERD_LOGIN_GRACE_TIME`, the wake rule and session revocation rest on sshpiperd v1.6.3 behavior. Reread it when you bump sshpiperd.
