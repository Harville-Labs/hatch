<script lang="ts">
import * as Alert from "@sivir-ui/svelte/components/alert";

let { message, class: className }: { message: string; class?: string } = $props();
</script>

<Alert.Root variant="error" class={className}>
  <Alert.Description class="text-sm text-foreground">{message}</Alert.Description>
</Alert.Root>
