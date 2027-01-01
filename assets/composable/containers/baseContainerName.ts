// The rename compose (<id>_name) and a Dozzle update (name-dozzle-old-<id>) make before
// removing a container, as renamedAway in removed_records.go.
const renamedAway = /^[0-9a-f]{12}_|-dozzle-old-[0-9a-f]{12}$/g;
// The task's id. A global service has the node's before it, where a replicated one has the slot.
const swarmTask = /(\.[a-z0-9]{25}){1,2}$/;

/** The name a container had before an update moved it aside. */
export function nameBeforeUpdate(name: string) {
  return name.replace(renamedAway, "");
}

/** The name a removed container ran under, as the live one of the same workload shows it. */
export function baseContainerName(name: string) {
  return nameBeforeUpdate(name).replace(swarmTask, "");
}
