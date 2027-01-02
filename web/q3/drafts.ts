// Only the composer subscribes to every keystroke. The idle timer needs
// to know whether the current draft is empty.
export function createDrafts() {
  const values = new Map<string, string>();
  const listeners = new Set<() => void>();
  return {
    get: (agent: string) => values.get(agent) ?? "",
    set(agent: string, text: string) {
      if (text) values.set(agent, text);
      else values.delete(agent);
      for (const update of listeners) update();
    },
    subscribe(update: () => void) {
      listeners.add(update);
      return () => { listeners.delete(update); };
    },
  };
}
export type Drafts = ReturnType<typeof createDrafts>;
