<script lang="ts">
import "../app.css";
import type { Snippet } from "svelte";

let { children }: { children: Snippet } = $props();

$effect(() => {
	const scheme = window.matchMedia("(prefers-color-scheme: dark)");
	const apply = () => document.documentElement.classList.toggle("dark", scheme.matches);
	apply();
	scheme.addEventListener("change", apply);
	return () => scheme.removeEventListener("change", apply);
});
</script>

{@render children()}
