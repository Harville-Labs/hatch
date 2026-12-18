import { z } from "zod/mini";

const amounts = z.object({ cpu: z.string(), memory: z.string() });

export const states = ["running", "starting", "suspended", "expired"] as const;

const workspace = z.object({
	name: z.string(),
	state: z.enum(states),
	image: z.string(),
	size: z.optional(z.string()),
	requests: amounts,
	limits: amounts,
	disk: z.string(),
	gpu: z.optional(z.number()),
	since: z.optional(z.string()),
	arch: z.optional(z.string()),
	expiresAt: z.optional(z.string()),
	docker: z.boolean(),
	desktop: z.boolean(),
	requested: z.boolean(),
	ssh: z.string(),
	sshConfig: z.optional(z.string()),
	remoteControl: z.optional(z.array(z.string())),
	remoteControlStatus: z.optional(z.record(z.string(), z.string())),
	inUse: z.optional(z.array(z.string())),
	change: z.optional(z.enum(["resized", "restarted"])),
	restartReason: z.optional(z.string()),
	repo: z.optional(z.string()),
	branch: z.optional(z.string()),
	repoDir: z.optional(z.string()),
	setup: z.optional(z.string()),
	setupStatus: z.optional(z.string()),
});

const settings = {
	image: z.optional(z.string()),
	size: z.optional(z.string()),
	disk: z.optional(z.string()),
	ttl: z.optional(z.string()),
	docker: z.optional(z.boolean()),
	desktop: z.optional(z.boolean()),
	arch: z.optional(z.string()),
	remoteControl: z.optional(z.array(z.string())),
	repo: z.optional(z.string()),
	branch: z.optional(z.string()),
	setup: z.optional(z.string()),
};
const template = z.object({ name: z.string(), ...settings });
const templateList = z.object({ templates: z.array(template) });

const totals = z.object({
	workspaces: z.number(),
	cpu: z.string(),
	memory: z.string(),
	storage: z.string(),
	gpu: z.number(),
});

const quotaReport = z.object({
	quota: totals,
	used: totals,
	architectures: z.optional(z.array(z.string())),
});

const size = z.object({
	name: z.string(),
	cpu: z.string(),
	memory: z.string(),
	requests: amounts,
	gpu: z.number(),
});

const session = z.object({
	user: z.string(),
	mcpUrl: z.string(),
	operator: z.boolean(),
	quota: quotaReport,
	options: z.object({
		images: z.array(z.string()),
		sizes: z.array(size),
		defaultSize: z.string(),
		disk: z.string(),
		remoteControl: z.optional(z.array(z.string())),
		remoteControlHarnesses: z.optional(
			z.array(z.object({ name: z.string(), shareable: z.boolean() })),
		),
	}),
});

const sshKey = z.object({
	fingerprint: z.string(),
	type: z.string(),
	comment: z.string(),
	line: z.string(),
	computer: z.optional(z.string()),
	origin: z.optional(z.string()),
	connectedAt: z.optional(z.string()),
	expiresAt: z.optional(z.string()),
	expired: z.optional(z.boolean()),
	lastUsedAt: z.optional(z.string()),
});

export const loginStates = ["none", "pending", "loggedIn", "failed"] as const;

const login = z.object({
	harness: z.string(),
	state: z.enum(loginStates),
	url: z.optional(z.string()),
	userCode: z.optional(z.string()),
	host: z.optional(z.string()),
	account: z.optional(z.string()),
	scopes: z.optional(z.array(z.string())),
	updatedAt: z.optional(z.string()),
});

export const signedInStates = ["yes", "no", "unknown"] as const;

export const remoteControlStates = [
	"installing",
	"install-failed",
	"waiting-login",
	"starting",
	"connected",
	"failed",
] as const;

const signIn = z.object({
	harness: z.string(),
	signedIn: z.enum(signedInStates),
	remoteControl: z.optional(z.string()),
	remoteControlUrl: z.optional(z.string()),
	remoteControlName: z.optional(z.string()),
	app: z.optional(z.string()),
	login: z.optional(
		z.object({
			state: z.enum(["pending", "loggedIn", "failed"]),
			url: z.optional(z.string()),
			userCode: z.optional(z.string()),
			message: z.optional(z.string()),
		}),
	),
	shared: z.boolean(),
	web: z.boolean(),
	pairs: z.optional(z.boolean()),
});
const pairing = z.object({ url: z.string(), expiresIn: z.number() });
const signInList = z.object({ signIns: z.array(signIn) });

const workspaceList = z.object({ workspaces: z.array(workspace) });
const keyList = z.object({ keys: z.array(sshKey) });
const envNames = z.object({ names: z.array(z.string()) });

export const checkStates = [
	"checking",
	"reachable",
	"unreachable",
	"refused",
	"invalid",
	"failed",
] as const;

const modelServer = z.object({
	name: z.string(),
	baseURL: z.string(),
	models: z.array(z.string()),
	key: z.boolean(),
});

const modelCheck = z.object({
	server: z.string(),
	state: z.enum(checkStates),
	models: z.optional(z.array(z.string())),
	more: z.optional(z.number()),
	message: z.optional(z.string()),
});

const modelServerList = z.object({
	servers: z.array(modelServer),
	check: z.optional(modelCheck),
});
const loginList = z.object({ logins: z.array(login) });
const deleted = z.object({ deleted: z.string() });
const workspaceLogs = z.object({
	container: z.string(),
	containers: z.array(z.string()),
	log: z.string(),
});
const errorBody = z.object({ error: z.string() });

const fleetWorkspace = z.object({
	name: z.string(),
	owner: z.string(),
	state: z.enum(states),
	image: z.string(),
	size: z.optional(z.string()),
	limits: amounts,
	disk: z.string(),
	gpu: z.optional(z.number()),
	docker: z.boolean(),
	desktop: z.boolean(),
	requested: z.boolean(),
	remoteControl: z.optional(z.array(z.string())),
	remoteControlStatus: z.optional(z.record(z.string(), z.string())),
	createdAt: z.string(),
	changedAt: z.optional(z.string()),
	expiresAt: z.optional(z.string()),
});
const fleetUser = z.object({
	name: z.string(),
	quota: quotaReport,
	keys: z.number(),
	computers: z.number(),
	lastKeyUse: z.optional(z.string()),
	web: z.boolean(),
});
const fleetWorkspaceList = z.object({ workspaces: z.array(fleetWorkspace) });
const fleetUserList = z.object({ users: z.array(fleetUser) });
const operatorAction = z.object({ action: z.string(), workspace: z.string(), owner: z.string() });

const apiToken = z.object({
	name: z.string(),
	createdAt: z.string(),
	expiresAt: z.string(),
	expired: z.boolean(),
});
const createdToken = z.object({ ...apiToken.shape, token: z.string() });
const tokenList = z.object({ tokens: z.array(apiToken) });

export const taskStates = ["queued", "running", "succeeded", "failed", "cancelled"] as const;

const task = z.object({
	id: z.string(),
	workspace: z.optional(z.string()),
	harness: z.string(),
	state: z.enum(taskStates),
	created: z.string(),
	updated: z.string(),
	repo: z.optional(z.string()),
	result: z.optional(z.string()),
});
const taskList = z.object({ tasks: z.nullable(z.array(task)) });

export type Workspace = z.infer<typeof workspace>;
export type WorkspaceState = Workspace["state"];
export type QuotaReport = z.infer<typeof quotaReport>;
export type Totals = z.infer<typeof totals>;
export type Size = z.infer<typeof size>;
export type Session = z.infer<typeof session>;
export type SshKey = z.infer<typeof sshKey>;
export type Login = z.infer<typeof login>;
export type LoginState = Login["state"];
export type WorkspaceLogs = z.infer<typeof workspaceLogs>;
export type SignIn = z.infer<typeof signIn>;
export type Pairing = z.infer<typeof pairing>;
export type FleetWorkspace = z.infer<typeof fleetWorkspace>;
export type FleetUser = z.infer<typeof fleetUser>;
export type ApiToken = z.infer<typeof apiToken>;
export type CreatedToken = z.infer<typeof createdToken>;
export type Task = z.infer<typeof task>;
export type TaskState = Task["state"];

export type Template = z.infer<typeof template>;
export type WorkspaceSettings = Omit<Template, "name">;
export type CreateInput = WorkspaceSettings & { name?: string; template?: string };

export const setupStates = [
	"cloning",
	"clone-failed",
	"setting-up",
	"setup-failed",
	"ready",
] as const;

export type UpdateInput = {
	image?: string;
	size?: string;
	ttl?: string;
	remoteControl?: string[];
};

export class ApiError extends Error {
	constructor(
		message: string,
		readonly status: number,
	) {
		super(message);
		this.name = "ApiError";
	}
}

async function errorMessage(response: Response): Promise<string> {
	const parsed = errorBody.safeParse(await response.json().catch(() => undefined));
	if (parsed.success) return parsed.data.error;
	return `hatch answered ${response.status} ${response.statusText}. Try again, or ask your administrator to check the hatch-api logs.`;
}

async function call<T>(schema: z.ZodMiniType<T>, path: string, init?: RequestInit): Promise<T> {
	const response = await fetch(path, {
		...init,
		credentials: "same-origin",
		headers: { Accept: "application/json", ...init?.headers },
	});
	if (!response.ok) throw new ApiError(await errorMessage(response), response.status);
	return schema.parse(await response.json());
}

function jsonBody(method: string, body: unknown): RequestInit {
	return { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
}

function signInAgain(err: unknown): never {
	if (err instanceof ApiError && err.status === 401) window.location.assign("/auth/login");
	throw err;
}

function workspacePath(name: string, action = ""): string {
	return `/api/workspaces/${encodeURIComponent(name)}${action}`;
}

export async function getSession(): Promise<Session | null> {
	try {
		return await call(session, "/api/session");
	} catch (err) {
		if (err instanceof ApiError && err.status === 401) return null;
		throw err;
	}
}

export async function signOut(): Promise<void> {
	const response = await fetch("/auth/logout", { method: "POST", credentials: "same-origin" });
	if (!response.ok) throw new ApiError(await errorMessage(response), response.status);
}

export async function listWorkspaces(): Promise<Workspace[]> {
	const list = await call(workspaceList, "/api/workspaces").catch(signInAgain);
	return list.workspaces;
}

export function getWorkspace(name: string): Promise<Workspace> {
	return call(workspace, workspacePath(name)).catch(signInAgain);
}

export function createWorkspace(input: CreateInput): Promise<Workspace> {
	return call(workspace, "/api/workspaces", jsonBody("POST", input)).catch(signInAgain);
}

export function updateWorkspace(name: string, input: UpdateInput): Promise<Workspace> {
	return call(workspace, workspacePath(name), jsonBody("PATCH", input)).catch(signInAgain);
}

export function wakeWorkspace(name: string): Promise<Workspace> {
	return call(workspace, workspacePath(name, "/wake"), { method: "POST" }).catch(signInAgain);
}

export function sleepWorkspace(name: string): Promise<Workspace> {
	return call(workspace, workspacePath(name, "/sleep"), { method: "POST" }).catch(signInAgain);
}

export async function deleteWorkspace(name: string): Promise<void> {
	const query = new URLSearchParams({ confirm: name });
	await call(deleted, `${workspacePath(name)}?${query}`, { method: "DELETE" }).catch(signInAgain);
}

export function getLogs(name: string, container: string): Promise<WorkspaceLogs> {
	const query = new URLSearchParams(container === "" ? {} : { container });
	return call(workspaceLogs, `${workspacePath(name, "/logs")}?${query}`).catch(signInAgain);
}

function templatePath(name: string): string {
	return `/api/templates/${encodeURIComponent(name)}`;
}

export async function listTemplates(): Promise<Template[]> {
	return (await call(templateList, "/api/templates").catch(signInAgain)).templates;
}

export async function saveTemplate(name: string, input: WorkspaceSettings): Promise<Template[]> {
	return (await call(templateList, templatePath(name), jsonBody("PUT", input)).catch(signInAgain))
		.templates;
}

export async function deleteTemplate(name: string): Promise<Template[]> {
	return (await call(templateList, templatePath(name), { method: "DELETE" }).catch(signInAgain))
		.templates;
}

export async function listKeys(): Promise<SshKey[]> {
	return (await call(keyList, "/api/keys").catch(signInAgain)).keys;
}

export async function addKey(line: string): Promise<SshKey[]> {
	return (await call(keyList, "/api/keys", jsonBody("POST", { key: line })).catch(signInAgain))
		.keys;
}

export async function removeKey(fingerprint: string): Promise<SshKey[]> {
	const path = `/api/keys/${encodeURIComponent(fingerprint)}`;
	return (await call(keyList, path, { method: "DELETE" }).catch(signInAgain)).keys;
}

function envPath(name: string): string {
	return `/api/env/${encodeURIComponent(name)}`;
}

export async function listEnv(): Promise<string[]> {
	return (await call(envNames, "/api/env").catch(signInAgain)).names;
}

export async function setEnv(name: string, value: string): Promise<string[]> {
	return (await call(envNames, envPath(name), jsonBody("PUT", { value })).catch(signInAgain)).names;
}

export async function clearEnv(name: string): Promise<string[]> {
	return (await call(envNames, envPath(name), { method: "DELETE" }).catch(signInAgain)).names;
}

export async function listTokens(): Promise<ApiToken[]> {
	return (await call(tokenList, "/api/tokens").catch(signInAgain)).tokens;
}

export function createToken(name: string, expiresIn: string): Promise<CreatedToken> {
	return call(createdToken, "/api/tokens", {
		...jsonBody("POST", { name, expiresIn }),
		cache: "no-store",
	}).catch(signInAgain);
}

export async function revokeToken(name: string): Promise<ApiToken[]> {
	const path = `/api/tokens/${encodeURIComponent(name)}`;
	return (await call(tokenList, path, { method: "DELETE" }).catch(signInAgain)).tokens;
}

export async function listTasks(name: string): Promise<Task[]> {
	return (await call(taskList, workspacePath(name, "/tasks")).catch(signInAgain)).tasks ?? [];
}

export type ModelServer = z.infer<typeof modelServer>;
export type ModelCheck = z.infer<typeof modelCheck>;
export type ModelServerList = z.infer<typeof modelServerList>;
export type ModelServerInput = { name: string; baseURL: string; apiKey: string };

function modelServerPath(name: string, action = ""): string {
	return `/api/model-servers/${encodeURIComponent(name)}${action}`;
}

export function listModelServers(): Promise<ModelServerList> {
	return call(modelServerList, "/api/model-servers").catch(signInAgain);
}

export function addModelServer(input: ModelServerInput): Promise<ModelServerList> {
	return call(modelServerList, "/api/model-servers", jsonBody("POST", input)).catch(signInAgain);
}

export function setServerModels(name: string, models: string[]): Promise<ModelServerList> {
	return call(modelServerList, modelServerPath(name, "/models"), jsonBody("PUT", { models })).catch(
		signInAgain,
	);
}

export function checkModelServer(name: string): Promise<ModelServerList> {
	return call(modelServerList, modelServerPath(name, "/check"), { method: "POST" }).catch(
		signInAgain,
	);
}

export function removeModelServer(name: string): Promise<ModelServerList> {
	return call(modelServerList, modelServerPath(name), { method: "DELETE" }).catch(signInAgain);
}

function loginPath(harness: string, action = ""): string {
	return `/api/logins/${encodeURIComponent(harness)}${action}`;
}

export async function listLogins(): Promise<Login[] | null> {
	try {
		return (await call(loginList, "/api/logins")).logins;
	} catch (err) {
		if (err instanceof ApiError && err.status === 401) signInAgain(err);
		return null;
	}
}

export function startLogin(harness: string, host?: string): Promise<Login> {
	const init = host === undefined ? { method: "POST" } : jsonBody("POST", { host });
	return call(login, loginPath(harness), init).catch(signInAgain);
}

export function sendLoginCode(harness: string, code: string): Promise<Login> {
	return call(login, loginPath(harness, "/code"), jsonBody("POST", { code })).catch(signInAgain);
}

export function endLogin(harness: string): Promise<Login> {
	return call(login, loginPath(harness), { method: "DELETE" }).catch(signInAgain);
}

function signInPath(name: string, harness = "", action = ""): string {
	const base = `${workspacePath(name)}/sign-ins`;
	return harness === "" ? base : `${base}/${encodeURIComponent(harness)}${action}`;
}

export async function listSignIns(name: string): Promise<SignIn[]> {
	return (await call(signInList, signInPath(name)).catch(signInAgain)).signIns;
}

export function startSignIn(name: string, harness: string): Promise<SignIn> {
	return call(signIn, signInPath(name, harness), { method: "POST" }).catch(signInAgain);
}

export function sendSignInCode(name: string, harness: string, code: string): Promise<SignIn> {
	return call(signIn, signInPath(name, harness, "/code"), jsonBody("POST", { code })).catch(
		signInAgain,
	);
}

export function retryInstall(name: string, harness: string): Promise<SignIn> {
	return call(signIn, signInPath(name, harness, "/install"), { method: "POST" }).catch(signInAgain);
}

export function pairDevice(name: string, harness: string): Promise<Pairing> {
	return call(pairing, signInPath(name, harness, "/pair"), {
		method: "POST",
		cache: "no-store",
	}).catch(signInAgain);
}

export function signOutOf(name: string, harness: string): Promise<SignIn> {
	return call(signIn, signInPath(name, harness), { method: "DELETE" }).catch(signInAgain);
}

function adminPath(name: string, action = ""): string {
	return `/api/admin/workspaces/${encodeURIComponent(name)}${action}`;
}

export async function listFleetWorkspaces(): Promise<FleetWorkspace[]> {
	return (await call(fleetWorkspaceList, "/api/admin/workspaces").catch(signInAgain)).workspaces;
}

export async function listFleetUsers(): Promise<FleetUser[]> {
	return (await call(fleetUserList, "/api/admin/users").catch(signInAgain)).users;
}

export async function operatorSleep(name: string): Promise<void> {
	await call(operatorAction, adminPath(name, "/sleep"), { method: "POST" }).catch(signInAgain);
}

export async function operatorWake(name: string): Promise<void> {
	await call(operatorAction, adminPath(name, "/wake"), { method: "POST" }).catch(signInAgain);
}

export async function operatorDelete(name: string): Promise<void> {
	const query = new URLSearchParams({ confirm: name });
	await call(operatorAction, `${adminPath(name)}?${query}`, { method: "DELETE" }).catch(
		signInAgain,
	);
}
