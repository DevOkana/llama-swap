<script lang="ts">
  import { t } from "$lib/i18n/index.svelte.js";
  import * as Dialog from "$lib/components/ui/dialog";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { KeyRound } from "@lucide/svelte";
  import { useManagerSession } from "$lib/managerSession.svelte";
  import Message from "./Message.svelte";
  const m = useManagerSession();
  let key = $state("");
</script>

<Dialog.Root bind:open={m.login}>
  <Dialog.Content>
    <Dialog.Header>
      <Dialog.Title>{t("logindialog.sign_in_to_model_manager")}</Dialog.Title>
      <Dialog.Description>{t("logindialog.your_manager_key_is_stored_only_for_this_tab_s_session")}</Dialog.Description>
    </Dialog.Header>
    <form
      class="grid gap-4"
      onsubmit={(e) => {
        e.preventDefault();
        m.connect(key);
        key = "";
      }}
    >
      <label class="grid gap-2">
        {t("logindialog.manager_key")}<Input type="password" autocomplete="off" required bind:value={key} />
      </label>
      <Message />
      <Button type="submit" disabled={m.loading || !key.trim()}><KeyRound />{t("logindialog.sign_in")}</Button>
    </form>
  </Dialog.Content>
</Dialog.Root>
