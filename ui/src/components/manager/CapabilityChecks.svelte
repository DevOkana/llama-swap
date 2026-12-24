<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import { capabilityFieldLabels } from "$lib/capabilities";
  import { capabilityNames, type CapabilityName } from "$lib/detectCapabilities";

  interface Props {
    checked: (name: CapabilityName) => boolean;
    toggle: (name: CapabilityName, on: boolean) => void;
    disabled?: (name: CapabilityName) => boolean;
  }

  let { checked, toggle, disabled = () => false }: Props = $props();
</script>

<div class="grid grid-cols-2 gap-2 sm:grid-cols-3">
  {#each capabilityNames as name (name)}
    <label class="flex items-center gap-2 text-sm">
      <input
        type="checkbox"
        checked={checked(name)}
        disabled={disabled(name)}
        onchange={(event) => toggle(name, event.currentTarget.checked)}
      />
      {t(capabilityFieldLabels[name])}
    </label>
  {/each}
</div>
