import type { CreateInput, Session } from "./api.ts";

export type CreateFields = {
	name: string;
	image: string;
	size: string;
	disk: string;
	ttl: string;
	docker: boolean;
	desktop: boolean;
	arch: string;
};

export function createFields(options: Session["options"]): CreateFields {
	return {
		name: "",
		image: "",
		size: options.defaultSize,
		disk: options.disk,
		ttl: "",
		docker: false,
		desktop: false,
		arch: "",
	};
}

export function createBody(fields: CreateFields, remoteControl: string[] | undefined): CreateInput {
	const text = (value: string) => value.trim() || undefined;
	return {
		name: text(fields.name),
		image: text(fields.image),
		size: fields.size || undefined,
		disk: text(fields.disk),
		ttl: text(fields.ttl),
		docker: fields.docker || undefined,
		desktop: fields.desktop || undefined,
		arch: fields.arch || undefined,
		remoteControl,
	};
}
