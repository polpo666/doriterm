import { Button, SettingRow } from "@doriface/ui";
import type { PendingUpdate } from "../update/update-store.ts";

export function UpdateRow({ update }: { readonly update: PendingUpdate }) {
  return (
    <SettingRow
      inline
      title="A new version is ready"
      description="This page reloads to use it."
      control={
        <Button variant="primary" onClick={update.run}>
          Reload to update
        </Button>
      }
    />
  );
}
