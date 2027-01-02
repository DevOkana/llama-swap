let mayLeave: ((hash: string) => boolean) | undefined;
let here = location.href;

// Window listeners run in the order they were added. App.svelte imports this
// module, so it runs before the router's listener and can hide the change.
window.addEventListener("hashchange", (event) => {
  if (!mayLeave || mayLeave(location.hash)) here = location.href;
  else {
    event.stopImmediatePropagation();
    history.pushState(history.state, "", here);
  }
});

export function guardLeave(check: (hash: string) => boolean): () => void {
  mayLeave = check;
  here = location.href;
  return () => { if (mayLeave === check) mayLeave = undefined; };
}
