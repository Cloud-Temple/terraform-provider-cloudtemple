***Warning: Using "Release Candidate" versions (-rc.X) in a **production environment** is **strongly discouraged**, as they may contain unresolved bugs and pose risks to the stability and security of your systems.***

# 1.14.0 (Unreleased)

FEATURES :

  * `cloudtemple_object_storage_bucket` now supports optional `console_access` and `vmi_access` consents. Refresh and import read both values. Changing a custom whitelist preserves consents granted outside Terraform. Switching to public access withdraws Console access and preserves VMI access, including when Terraform resolves the access type during apply (#568).
  * `cloudtemple_compute_virtual_machine`: add `memory_limit` in bytes, with `-1` for unlimited memory. The setting is applied during provisioning and updated in place; refresh and import read the platform limit. Sizing requests omit any unspecified limit or reservation. Finite limits must be positive whole MiB and at least the effective reservation. Managing the setting requires readable limit metadata. Standalone refresh cannot distinguish managed limits from values learned from the platform. If the API returns conflicting data or stops reporting a known limit, refresh warns and retains the previous value. Check the actual limit before relying on the plan (#565).

UPGRADE NOTES :

  * The `cloudtemple_object_storage_bucket` resource uses the bucket name as its Terraform ID on creation and import. This preserves the name returned by the creation activity in v1.13.0. Use the resource's `name` to reference a bucket and the `cloudtemple_object_storage_bucket` data source's `id` to obtain its API UUID. If state already contains a UUID distinct from the name, the provider keeps it and verifies the name and UUID before refresh, update or deletion. Matching buckets require no reimport.

  * `cloudtemple_object_storage_bucket` requires readable consents to preserve unmanaged access when sending client IP ranges. If the Object Storage API omits a required consent, the provider stops before updating the whitelist. A non-empty `whitelist` with `public` or `private` access now fails validation even if the previous plan showed no changes. Remove the list or set it to `[]` to keep the current access mode. Use `custom` to allow specific IP ranges. If `ignore_changes` retains an incompatible list or access mode, the provider refuses the write. Remove the conflicting lifecycle rule before applying (#568).

  * The `cloudtemple_object_storage_bucket` resource and data source require HTTP 200 on individual bucket reads. Partial responses (HTTP 206) now fail refresh, import, data source reads and whitelist preflight checks. Check API access and retry with a complete response.

  * `cloudtemple_compute_iaas_opensource_virtual_machine`: `cpu` and `memory` must now be at least 1, and known, explicitly declared `cpu` and `num_cores_per_socket` values must be divisible (cores are already constrained to at least 1). Declared pairs are validated before `lifecycle.ignore_changes`, including unchanged configurations and unrelated updates; resolved creation pairs are also checked. Effective existing-VM topology, including values adjusted by `ignore_changes`, remains an authoritative backend check, as do omitted/unknown topology and the enabled-pool host capacity limit. Deferred rejection can occur after earlier apply actions, including replication-policy changes or powering off the VM; power restoration is best effort. No field-shape, API payload, or state-migration change is introduced (#542).

  * `cloudtemple_compute_iaas_opensource_virtual_machine`: cloud-init examples now use `file()` to supply plain YAML. For existing configurations using `filebase64()`, correcting `cloud_init` plans a VM replacement because the attribute is creation-only; it does not update the existing guest in place. To avoid replacement for this change, leave the current value unchanged or add `lifecycle { ignore_changes = [cloud_init] }` to the resource. Ignoring changes does not apply the corrected YAML to the existing guest; newly created VMs still use the declared value. Review the plan before applying (#540).

  * `cloudtemple_public_cloud_vm_snapshot`: documents `public_cloud_vm_instances_snapshot` as an alternative to `public_cloud_vm_instances_management` for creating and deleting snapshots without granting full VM management. Either write role can be used; `public_cloud_vm_instances_read` and `activity_read` remain required. Existing tokens and configurations remain valid, and no configuration change is required (#554).

  * `cloudtemple_compute_virtual_machine`: when `memory_reservation` is omitted, the provider no longer sends zero in sizing requests. This includes deployment from a clone, content library or marketplace image. A source reservation may carry over and affect cluster admission. Removing the argument does not request a reset. Every sizing request includes a configured reservation. An unchanged reservation alone does not trigger a request or a limit check. If `memory_limit` is omitted and the API has never reported a limit, the API validates the reservation. Contradictory metadata or a missing previously observed limit blocks reservation changes. Terraform does not refresh the reservation. To clear it, set `memory_reservation = 0` explicitly and verify the result on the platform. Terraform may plan no change when switching from an omitted value to zero (#565).

  * **`cloudtemple_compute_virtual_machine` — Windows administrator password:** `customize.windows_config.password` is now required and validated at plan time. Configurations with an omitted or noncompliant password now fail `terraform plan`, including unchanged existing configurations. Supply at least 8 characters from at least 3 of the 5 documented character categories, without `administrator` or `administrateur` (case-insensitive). A template's stricter local password policy may still reject an API-compliant password. The domain-join account's `domain.admin_password` is unaffected. **Applying a password change powers off a running VM and reruns Windows guest customization**, even if the plan shows an in-place update and `allow_vm_restart` is false. Schedule downtime. To avoid re-customizing an existing guest, add `lifecycle { ignore_changes = [customize] }` alongside the compliant configuration and verify the plan before applying. This suppresses all updates to the block and leaves the guest password unchanged. Validation still applies and new or replacement VMs use the declared block (#562).

BUILD AND DEPENDENCIES :

  * Building the provider requires Go 1.26 or later. CI and release builds use Go 1.26.12. This release updates Terraform Plugin SDK v2 to v2.41.1, go-retry to v0.5.0 and golang.org/x/net to v0.64.0.

BUG FIXES :

  * `cloudtemple_compute_virtual_machine` keeps a reservation change pending after a rejected sizing request or failed activity. The next plan retries the change even when no other settings changed (#565).

  * `cloudtemple_compute_virtual_machine` validates `memory_limit` against the configured reservation sent in the same request. A larger or missing reservation in the API response no longer prevents Terraform from restoring both settings (#565).

  * VM updates now respect `ignore_changes` on OpenIaaS `num_cores_per_socket`, `secure_boot` and `boot_firmware`, and on VMware `memory_hot_add_enabled`, `cpu_hot_add_enabled`, `cpu_hot_remove_enabled` and `boot_options`. Resizing a VMware VM no longer reapplies ignored BIOS or EFI changes.

  * On VMware and OpenIaaS, an ignored change to `os_network_adapter.ip_address` no longer causes a rename or another update to request the ignored static IP.

  * `cloudtemple_compute_iaas_opensource_virtual_machine`: reject nonpositive CPU/memory and incompatible declared CPU/socket topology during configuration validation, before `lifecycle.ignore_changes`. Validate resolved topology on creation passes only: existing-ID plans may be intermediate replacements decided by Terraform Core via `-replace` or `replace_triggered_by`, even without a schema `ForceNew` change. This prevents inherited intermediate topology from rejecting valid replacements; effective in-place topology remains checked by the API (#542).

  * `cloudtemple_compute_iaas_opensource_virtual_machine`: correct the cloud-init examples to read plain YAML with `file()` and use the bundled configuration files in both deployment examples. The shared cloud-config writes a marker file instead of creating a user with a fixed password and passwordless sudo. Clarify that `cloud_config` is required when using cloud-init, `network_config` is optional, and changing the configuration replaces the VM (#540).

  * `cloudtemple_object_storage_bucket`: importing an existing bucket now reads it by the imported bucket name instead of the still-empty `name` attribute. Previously import requested the bucket list and failed with `cannot unmarshal array into Go value of type client.Bucket`. Empty bucket names are now rejected before making a read request. The `whitelist` attribute is still not refreshed from the API (#504); importing a custom-access bucket therefore leaves that attribute unset (#552).
  * `cloudtemple_object_storage_bucket`: a failed whitelist update now restores the previous `whitelist` and `access_type` in Terraform state, whether the API request is rejected or the activity wait fails. The next plan proposes the change again instead of incorrectly reporting no changes (#551).

# 1.13.0 (December 8th, 2026)

UPGRADE NOTES :

  * **`cloudtemple_compute_virtual_machine` — cloud-init on HA-protected VMs:** we recommend using VMware `guestinfo` through `extra_config`. Supplying cloud-init data through the provider's `cloud_init` attribute or vApp Properties carries a risk of reinitialising the VM's guest configuration when HA restarts it after a host crash. See the [VMware cloud-init guide](docs/guides/vmware-cloud-init-updates.md#virtual-machines-protected-by-high-availability-ha).
  * ⚠️ **`cloudtemple_compute_virtual_machine` — a `cloud_init` value the platform cannot store faithfully is now refused at plan time, on creation as well as on update.** The platform does not reject such a value, it stores a **mutated** one: it trims surrounding whitespace and HTML-escapes `&`, `<`, `>`, `"`, `'`, `/`, a backtick and a backslash into character references — not all eight on every write path, as the measurements below show. This was measured in three places on a live machine — vCenter holds `&#x2F;` where a `/` was sent, the OVF environment handed to the guest carries the escaped form, and an SSH key cloud-init installed from such a value had **both** of its `/` replaced, so it could never authenticate; a control machine with the same image and configuration but a key without `/` came out intact. Nothing reported any of it: the apply succeeded, the machine booted, and the declared value never took effect. The refusal applies the **stricter of the two write paths**, before a plan knows which path a value will take. The vApp-property endpoint used by updates was measured escaping **all eight** characters, with the exact forms `&#x2F; &amp; &lt; &gt; &quot; &#x27; &#96; &#x5C;`. The **deployment** endpoint used at creation does not agree with it, and does not agree with itself across environments: one measurement found it escaping `/`, a later one on another environment found it escaping `<` alone and storing the other seven verbatim. A configuration refused here may therefore be one that **creation** would have stored faithfully on a given environment — the refusal is deliberately conservative on that point, because nothing in a plan can tell which behaviour the target endpoint has. Affected by construction: a `seedfrom` URL, the Base64 body of most SSH public keys, any `filebase64()` payload whose encoding contains `/`, and a password carrying one of those characters. There is no provider-side way to make such a value work until the platform stops escaping, so remove the key or declare a form free of those characters. **This applies to a declaration whether or not it changed**, so a machine created before this release with such a value fails `terraform validate` until its configuration is corrected — keeping it is not an option. Both corrections apply **in place**: the vApp of such a machine holds the escaped value while state holds the declared one, and that difference is no longer reported as drift, because it is this provider's own intent in the form the platform stored it. The recognition works by **reversing** the escaping rather than reproducing it: the two write paths were measured escaping different subsets of the same eight characters, so there is no single forward form to compare a live value against. Reversing is indifferent to the subset. The table holds the forms that were measured — `&#x2F; &amp; &lt; &gt; &quot; &#x27; &#96; &#x5C;`, plus surrounding whitespace — and nothing else: an entity form that has not been observed (`&#38;`, say) is left alone, because recognising it would mean treating a third party's edit as this provider's own value. Such a key still reports `a changed vApp property has drifted`, and the exit is `terraform state rm` followed by `terraform import`, after which the declared keys are adopted — the guide gives the sequence (#549).
  * ⚠️ **`cloudtemple_compute_virtual_machine` — a key declared in both `cloud_init` and `deploy_options` is now refused at plan time.** Creation merges the two maps into a single deployment request and gives `deploy_options` precedence, so for a shared key the `cloud_init` value was dropped before the request was built, never reached the machine, and was still recorded in state as though it had been applied — nothing reported it. Such a configuration now fails `terraform plan`, on creation as well as on update, and whether or not the key changes; when the map is computed from another resource and the plan cannot see it, the creation refuses it before any platform call instead. **Remove the key from `cloud_init`, not from `deploy_options`**: the two moves are not equivalent. `deploy_options` is `ForceNew`, so editing it **replaces the machine**, whereas removing the key from `cloud_init` is an in-place change that deliberately does **not** delete the vApp property — `deploy_options` still declares that value and the machine keeps it. Nothing about the machine changes, and no restart opt-in is required even while it is running. The refusal is confined to the **overlap**: `cloud_init` alongside unrelated `deploy_options` remains valid, and `deploy_options` may own a cloud-init key outright as long as `cloud_init` does not also claim it (#549).
  * ⚠️ **`cloudtemple_compute_virtual_machine` — `cloud_init` is now resynchronised from the machine on refresh.** The attribute was a write-only record of the last applied intent, so a value changed outside Terraform stayed invisible for ever. A machine whose vApp properties were changed out of band will show a one-time reconciling diff on the first plan after the upgrade: the values the plan proposes to put back are the ones your configuration declares, and the ones it replaces are what the machine actually holds. Review it before applying. **On a running machine that diff makes `terraform plan` fail**, because a `cloud_init` change requires a stopped machine — set `allow_vm_restart = true` to let the provider power-cycle it, or apply `power_state = "off"` in the same plan. A value the **platform deformed on creation** is deliberately left alone, so it produces no diff: the deployment API was observed trimming surrounding whitespace and HTML-escaping `/`, which concerns a `seedfrom` URL, a raw `public-keys`, a password carrying special characters, and any Base64 payload containing `/`. Recording what the machine reports for those keys would raise a difference the update path then refuses to write back, permanently. Drift on them is therefore not detected, exactly as in releases before 1.13.0. The resynchronisation never adopts a property Terraform does not already track, never removes a tracked key, never touches a key `deploy_options` declares, never touches a key whose recorded value this provider could not write back, and never fails (anomalies are reported as warnings and leave the recorded value in place), so a configuration that has not changed — including one whose machine was created by clone or from scratch, neither of which sends deploy options — is not affected (#549).
  * ⚠️ **`cloudtemple_compute_virtual_machine` — a declared `cloud_init` key now overwrites the value already on the machine, where it was previously refused.** Until this release the provider refused to take over a vApp property it had not created, which made an **imported** machine unmanageable: `terraform import` records no `cloud_init`, so every declared key is untracked, and on a machine deployed with cloud-init every one of them already exists — no configuration could converge, not even one declaring exactly the values the machine held. The declared value now wins. The write is a replacement of the existing property, so metadata provided by the image's OVF survives, and a declared value identical to the live one plans no write at all. Two consequences to weigh before upgrading. First, **the plan under-reports it**: `cloud_init` holds only keys already in state, so after an import the plan reads as a creation (`+ cloud_init`) while the apply replaces a value the plan never showed — read the machine's vApp properties before the first apply on an imported resource. Second, an adopted key is **managed** from then on, so removing it from the configuration later deletes the vApp property, exactly as for a key Terraform created (#549).
  * **`cloudtemple_compute_virtual_machine` — `allow_vm_restart` now also authorises a power cycle for a `cloud_init` change.** The flag was introduced for sizing changes that cannot be applied while the machine runs (#397); its scope now includes cloud-init updates. A configuration that already sets it to `true` and that changes `cloud_init` will have the machine powered off, changed, verified and powered back on in a single apply, where that change was previously refused outright. The default is unchanged (`false`), and without the opt-in a `cloud_init` change on a running machine is refused at **plan** time rather than after an apply has begun. A change that needs no vApp write, because the machine already holds the declared values, never interrupts anything (#549).

BUG FIXES :

  * `cloudtemple_compute_virtual_machine`: changed `cloud_init` values now update and verify VMware vApp properties instead of silently recording unapplied values in state. The update is always performed on a stopped machine, and the provider can now take care of that: with `allow_vm_restart = true` it powers the machine off, applies and verifies the change, then powers it back on. Applying `power_state = "off"` in the same apply needs no opt-in, and a machine that is already stopped is started when the configuration asks for a running one — `allow_vm_restart` authorises **interrupting** a running machine, not starting a stopped one. Without the opt-in, changing `cloud_init` on a running machine is refused at **plan** time, and the whole configuration is validated before anything is powered off, so a change that could never be applied costs no downtime. Only `power_state` and `allow_vm_restart` may change in the same apply as `cloud_init` in an **in-place update**; every other change is now refused at **plan** time, naming the offending attribute, so the operator learns before an apply begins rather than once the update path has been entered. The refusal is evaluated again at apply, and that copy remains the authoritative one: when the other attribute's new value is unresolved at plan time the plan deliberately lets it through, because an unresolved value reports as changed whether or not it will be, and refusing on that would block a legitimate plan. The attribute named is now stable across runs — schema iteration order is random, so a configuration changing several attributes previously named a different one each time. A `ForceNew` change such as `deploy_options` asks for a replacement and is unaffected by any of this. A key declared in **both `cloud_init` and `deploy_options`** is now refused at **plan** time, on creation as well as on update and whether or not the key changes. Creation merges the two maps into a single deploy request and gives `deploy_options` precedence, so the `cloud_init` value for a shared key was silently dropped, never reached the machine, and was still recorded in state as though it had been applied; the update path refused such a key too, but only once the apply had begun and only for a key that changed, so a collision already sitting in state was never reported at all. The refusal is scoped to the **overlap**, not to using both attributes: `cloud_init` alongside unrelated `deploy_options` remains valid, and `deploy_options` may own a cloud-init key outright as long as `cloud_init` does not also claim it. Resolving a collision is asymmetric: `deploy_options` is `ForceNew`, so editing it **replaces** the machine, while removing the key from `cloud_init` is an in-place change which deliberately does **not** delete the vApp property, because `deploy_options` still declares that value and the machine keeps it — that is the only non-destructive way out, and the guide gives it. The resource ID and the existing schema are preserved; creation behaviour is **not** unchanged, since it now refuses a collision and a value the platform cannot store faithfully, both before any platform call. The public API supports non-atomic add/delete operations and normalizes some strings; unsupported values are refused before writing, and that refusal now also applies at **creation** — at plan time, and again on the resolved configuration at the top of the create, before anything is deployed. The second copy is what covers a value the plan cannot see: the SDK does not validate an unknown value, and an unresolved map reads as empty in the collision guard, so a `cloud_init` computed from another resource reached the deployment request unchecked. The platform does not reject a value it cannot carry — it stores a mutated one, trimming surrounding whitespace and HTML-escaping `&`, `<`, `>`, `"`, `'`, `/`, a backtick and a backslash. Which of those a given value actually meets depends on the **write path**, and the two paths were measured disagreeing: the **vApp-property** endpoint used by updates escapes all eight, with the exact forms `&#x2F; &amp; &lt; &gt; &quot; &#x27; &#96; &#x5C;`, while the **deployment** endpoint used at creation does not agree with it and does not agree with itself across environments — one measurement found it escaping `/`, a later one on another environment found it escaping `<` alone and storing the other seven verbatim. The refusal therefore applies the stricter of the two paths, before a plan can know which path a value will take, and UPGRADE NOTES states what that costs. Three measurements on a live machine agree: vCenter holds `&#x2F;` where a `/` was sent, the OVF environment handed to the guest carries the escaped form, and an SSH key cloud-init installed from such a value had both of its `/` replaced and could never authenticate, while a control machine with the same image and a key without `/` came out intact. The apply reported success throughout. The diagnostic names the key and locates the offending character, because an operator looking at kilobytes of Base64 cannot find it unaided, and several offending keys are reported in a stable order rather than in map iteration order. A change that needs no vApp write at all, because the machine already holds the declared values, never interrupts anything: the power cycle is skipped entirely and only the declared power state is settled. Failed updates retain prior Terraform intent, with one deliberate exception: when the vApp transaction was **verified** and a later step failed (the general read of the machine, or the power settlement), the applied values are **kept** in state — rolling them back would be permanent, for a **removed** key, since the refresh never removes one it can no longer observe, so a later apply would see a managed property that has gone missing and refuse; an added key would now recover on its own, because a declared key the machine already carries is adopted, but the rule covers both, as rolling back an intent the machine has accepted also hides a write that really happened. When a vApp write was **attempted** — whatever outcome it reported, since a lost response still mutates the vApp — the machine is deliberately left **stopped** and requires backend reconciliation before retrying or powering on; the provider will not restart it, unlike the sizing power-cycle that shares the same flag, whose single atomic PATCH can safely be compensated. When no write was attempted, the provider gives back the power state it took away — subject to the safety rule below — and still fails the apply. A power-off it could not confirm is reported as uncertain rather than as "nothing happened", and is never followed by a power-on that could race a shutdown still settling; a power action is only ever recorded after a live read confirms its effect, and a machine observed in a transitional or unrecognised state is left untouched rather than driven on the assumption that it is in the opposite stable state. That rule now also holds on the way **out of a failed apply**. The SDK persists the values an update had *planned* when it returns an error, so a machine this path deliberately leaves stopped was recorded as running — the one state the provider knows it is not in. A failed update now records the last power state a live read confirmed, and nothing at all when none did, so the prior state stands; a transitional or unrecognised state confirms nothing and leaves the last stable observation in place. A refusal whose observation contradicts the planned value no longer freezes the state either, since freezing it would keep precisely the answer that read has just ruled out. The provider never **starts** a machine without positive evidence that doing so is safe — observably stopped, no duplicate vApp entry for a managed `cloud_init` key, and a vApp still identical to the one it verified — because "this apply wrote nothing" does not rule out another writer having left a duplicate behind; it is left stopped with a diagnostic instead. Powering a machine **off** requires none of that. The power cycle exists to make the vApp edit safe: it does **not** make cloud-init re-run inside the guest, which for a given instance ordinarily requires more than a reboot. Finally, a **refresh now resynchronises `cloud_init` from the live vApp**, so a value changed outside Terraform becomes a plan instead of staying invisible — the attribute was previously a write-only record of the last applied intent. The resynchronisation only ever **replaces a value**, on a key already recorded in state that this attribute actually owns: it never adopts an untracked property, never removes a recorded key, never touches a key that `deploy_options` also declares, never touches a key whose recorded value it could not write back, and never fails. Each of those bounds keeps an **unchanged configuration from planning**. A machine's vApp also carries properties from the image it was deployed from, from `deploy_options` and from the platform, and adopting those would make the next plan propose to delete values the operator never declared. A machine created by **clone or from scratch** receives no deploy options at all, so it legitimately records keys its vApp never held; dropping them would make an unchanged configuration plan, and that plan is refused outright on a running machine without `allow_vm_restart`. A key present in **both maps** is sent with its `deploy_options` value, which the update path then refuses for collision, so recording the live value would leave a difference that can never converge. And a value the platform **deformed on creation** would leave the same kind of difference: state written before this release can hold a value the update path refuses, and the deployment API was observed to trim surrounding whitespace and to HTML-escape `/` as `&#x2F;`, so recording the deformed form for a `seedfrom` URL, a raw `public-keys`, a special-character password or a Base64 payload containing `/` would raise a diff the update path refuses to apply — permanently, and on a running machine the plan itself would fail. The platform deforms the value **on the machine**, not only the copy it reports back — measured in vCenter, in the OVF environment handed to the guest, and in an installed SSH key — which is why creation now refuses such values outright; for a machine that already carries one, the way out is the planner recognising the escaped form of this provider's own recorded intent, not anything the refresh could record. An unreadable vApp, a duplicate entry for a tracked key, or a non-string value are reported as **warnings**, per key, and leave the recorded value in place — a failed refresh would take the whole plan with it and leave no provider-side recovery. A machine declaring no `cloud_init` does not have its vApp read at all. This repairs a state left by the original silent-update defect **where the key exists on the machine**; a key the machine never received — a `cloud_init` declared on a clone or a from-scratch creation — is kept as declared and stays silent until its value changes. A property deleted **outside Terraform** no longer leaves such a configuration with no move at all: **removing** the key from `cloud_init` now converges and writes nothing, because the machine is already in the end state asked for, and a running machine is not interrupted. It used to be refused with the message written for a value *change* — and that half stays refused, since a replacement clones the live descriptor and there is none left, so a fresh property would carry invented metadata and silently resurrect something that was deliberately deleted. With neither move available the only exit was `terraform state rm` followed by `terraform import`. Two smaller points from review. **Cancelling an apply**, or reaching the operation timeout, after the machine has been powered off leaves it **stopped**: the provider does not power it back on, for the same reason it does not after an attempted write, and the guide now says so. And the request and response bodies of the vApp property endpoint are now **masked in full** at `TF_LOG=DEBUG`: a descriptor carries its secret as a *value* (`{"id":"password","value":"..."}`) rather than under a secret-bearing *key*, and cloud-init `user-data` routinely embeds credentials of its own, so the provider's key-based redaction could not reach either — and the keys may arrive in any order, which rules the approach out rather than merely complicating it. This covers the endpoint this update path writes to; it does **not** cover the deployment body sent at creation, nor the virtual machine `GET` whose response echoes `vAppProperties`. Both predate this change, both still log their values, and both need a fix of their own. (#549). See [the update and recovery guide](docs/guides/vmware-cloud-init-updates.md).
  * `cloudtemple_compute_iaas_opensource_replication_policy` (resource and both data sources), `cloudtemple_compute_iaas_opensource_virtual_machine`: the **32-bit builds** (`386` and `arm`) no longer fail to read an Open IaaS replication policy. The Compute API returns `lastRun.start` and `lastRun.end` as Unix timestamps in **milliseconds**, which do not fit a 32-bit integer, and the provider decoded them into a platform-sized integer — so on those artifacts the read was refused outright (`json: cannot unmarshal number 1759830000000 into Go struct field ... of type int`). The failure was not confined to the replication surfaces: the Open IaaS virtual machine resource resolves its replication policy on **every** read, so on a 32-bit build `plan` and `refresh` failed for every Open IaaS virtual machine whose replication policy carried such a timestamp. The field had been absent from API responses for a while and is being restored, which is what brings the defect into reach. Builds for 64-bit platforms (`amd64`, `arm64`) were never affected. The timestamps are now decoded as 64-bit integers, and the `last_run.start` / `last_run.end` attributes are stored as a 64-bit float instead of a platform-sized integer — which, on the same builds, would have written a silently wrong value (a truncated, negative timestamp) into the state rather than failing. The **published type of both attributes is unchanged**: they were, and remain, Terraform numbers, so no configuration change is required, **no state migration is performed or needed**, and the upgrade is not expected to produce a diff. Outside the range in which a 64-bit float keeps every millisecond (±2^53 milliseconds, i.e. beyond year 287396 — unreachable for a real replication run), the read is now refused with an explicit diagnostic naming the policy, the attribute and the value, instead of recording a timestamp whose exactness cannot be guaranteed (#543).
  * `cloudtemple_object_storage_bucket`: the bucket `whitelist` is now sent to the Object Storage API in the `ipWhiteList` field (`[{ "cidr": "…" }]`) instead of the `whitelist` field, which the API deprecated on May 25th, 2026 (end of support August 25th, 2026) and will remove in an upcoming release. Without this change, creating a `custom` bucket or updating the whitelist of an existing one fails once the field is removed. The Terraform schema is **unchanged**: `whitelist` is still a list of CIDRs, so no configuration change is required, **no state migration is performed or needed**, and the upgrade is not expected to produce a diff. As before, the configured list is the bucket's **whole** whitelist, so a range added from the console and not declared in Terraform is removed at the next whitelist update: the `whitelist` field already removed its access, and `ipWhiteList` also deletes the stored entry. The provider sends no `description`, so the description of a range declared in Terraform and labelled from the console is kept (#545).

# 1.12.1 (September 18th, 2026)
<img id="latest" src="https://badgen.net/badge/channel/latest/yellow" alt="Channel: latest" />

BUG FIXES :

  * `cloudtemple_public_cloud_vm_instance`, `cloudtemple_compute_virtual_machine`, `cloudtemple_compute_iaas_opensource_virtual_machine`: planning the **replacement** of a virtual machine whose inline `os_network_adapter` carries a VPC static `ip_address` no longer fails with `ip_address ... is ALREADY registered ... for virtual machine <its own id>`. Terraform plans a replacement in two passes, and the second one — the create half — carries no prior state, so the plan-time IPAM collision check introduced in 1.12.0 could not recognise the virtual machine's own registration and reported it as a conflict. On `cloudtemple_public_cloud_vm_instance`, where `cloud_init` and the inline adapters are `ForceNew`, this blocked the plan of any such change. The plan-time check now runs only when the plan carries the resource's identity: an in-place change, or the first pass of a replacement plan — which still refuses an address held by another machine, before the current one would be destroyed. A fresh create and the create half of a replacement are deferred to the authoritative pre-create check, whose verdict is unchanged (its diagnostic now also says what to do when the holder is the machine being replaced): under the default destroy-before-create ordering it runs after the old machine is destroyed and re-reads the IPAM plane, and with `create_before_destroy` the old machine still holds the address, so the create is refused before anything is created. Because the platform reclaims the registration shortly after the destroy rather than instantly, a replacement `apply` may in rare cases be refused once, naming the destroyed machine as the holder; re-running `apply` converges, and the diagnostic now says so (#533).
  * `cloudtemple_compute_virtual_machine`, `cloudtemple_compute_iaas_opensource_virtual_machine`: the IPAM collision check now also recognises the virtual machine's **own** static IP registration by the MAC address of one of its adapters, not only by the registration's machine link. The VPC plane addresses a registration by MAC and these two surfaces register by MAC, so a registration the platform does not link back to the machine was reported as a conflict on a plan or an update of the very machine that holds it (#533).

# 1.12.0 (September 16th, 2026)

UPGRADE NOTES :

  * ⚠️ **`cloudtemple_public_cloud_vm_instance` — `ip_address` on a non-VPC network is now rejected instead of being silently ignored.** Until this release the inline `os_network_adapter` block accepted `ip_address` on a Private Backbone network, where the platform simply discards it: no static IP was ever registered and no error was raised, so the value was dead configuration. It is now refused at apply, before the VM is created, with a diagnostic naming the block. If a configuration carries `ip_address` on a Private Backbone adapter, remove it (the address was never applied) or move the adapter to a VPC network.
  * The inline `os_network_adapter` block remains `ForceNew`. Now that VPC networks are accepted there, be aware that changing an interface's `network_id` or `ip_address` **replaces the virtual machine**. To relocate an adapter, or move its VPC static IP, in place, manage it with a `cloudtemple_public_cloud_vm_network_adapter` resource instead.

ENHANCEMENTS :

  * `cloudtemple_compute_virtual_machine`, `cloudtemple_compute_iaas_opensource_virtual_machine`, `cloudtemple_public_cloud_vm_instance`: an inline `os_network_adapter` whose `ip_address` is **already registered** on the target VPC private network is now rejected before anything is created or changed. This was measured live during a 25-way concurrent create: the platform does **not** refuse a taken address — it creates the virtual machine, reports success, and silently registers nothing, while Terraform records the requested address in the state. Because `ip_address` is write-only, no later `refresh` compares it to the platform and no future `plan` re-enters the reconciliation, so the divergence is permanent and invisible; a pre-flight is the only place it can be caught. The check reads the private network's static IPs through the strict listing and **fails closed**: an unreadable listing refuses the apply rather than assume the address is free, because that failure is transient and retryable while a wrong state is not. An address already registered to the resource being updated is not treated as a conflict, so a no-op apply on an existing adapter still converges (#376).
  * `cloudtemple_compute_virtual_machine`: the inline `os_network_adapter` block gains an `ip_address` argument, so a VMware virtual machine can be placed on a VPC private network **with a chosen static IP** without reaching for the standalone adapter resource. The address is applied by the adapter patch the resource already performs, and relocated in place when it changes. As on the OpenIaaS resource, `ip_address` requires `network_id` to reference a VPC-backed network — the platform silently discards the value on a plain network — it cannot be used when another block targets the same network, both preconditions are enforced on create and on update before any change is pushed, and the argument is write-only (the platform never echoes the registration, which is addressable only by MAC). Requires the `vpc_read` scope on the token when used (#376).
  * `cloudtemple_compute_iaas_opensource_virtual_machine`: the inline `os_network_adapter` block gains an `ip_address` argument, so an OpenIaaS virtual machine can be created on a VPC private network **with a chosen static IP** in a single `terraform apply`. This closes the API gap that had blocked the feature: the Compute VM-create endpoint now accepts `networkAdapters[].ipAddress`, verified live against the API rather than inferred from the schema. `ip_address` requires `network_id` to reference a VPC-backed network — on a plain network the platform silently discards the value, so the provider rejects it before anything is created. It is likewise rejected when another `os_network_adapter` block targets the same network, because the platform assigns an explicit address per (virtual machine, network) pair and refuses one address for several adapters — a refusal that, left to the platform, arrives from the create activity and leaves an untracked virtual machine behind. Both preconditions are enforced on update as well as on create, so adding the argument to an existing adapter cannot bypass them, and the check runs before any other change in the same apply is pushed. A rejected configuration therefore leaves neither a partial platform change nor any planned value in the state: the resource's top-level preflights now preserve the previous state in full, which matters because a write-only attribute is never corrected by a later refresh. Should another refusal later in the apply (for example a sizing change refused because `allow_vm_restart` is `false`) still record a planned address, the value converges on the next apply: the reconciliation compares the configuration against the live platform rather than against the state, and, whenever an update reaches the device reconciliation, it is entered as soon as an address is configured — not only when the block itself changed, which would otherwise leave an optimistically recorded address permanently unapplied. A relocation that fails likewise restores the previous address in the state, so the failure stays retryable instead of becoming permanent. Omitting it on a VPC network lets the platform auto-assign an address. Changing it later relocates the static IP in place. The argument is write-only: the platform never echoes the registration on the adapter object (it is addressable only by MAC), so the value recorded in the state is the last one applied and an out-of-band change is not reported as drift. It works on a marketplace-item deploy as well as a template create: the marketplace deploy endpoint accepts `networkData[].ipAddress` even though its published swagger omits the field, so the same two preconditions run before the deploy POST and the chosen address is carried through. Sending it is guarded by a wire-shape test and a source-level check, because a dropped field there would be answered with a 201 and an arbitrary address — a silent downgrade a write-only attribute never recovers from. Requires the `vpc_read` scope on the token when used (#376).
  * `cloudtemple_public_cloud_vm_instance`: the inline `os_network_adapter` block now accepts **VPC networks**, so a virtual machine can be created directly on a VPC private network — including a VPC-only machine — in a single `terraform apply`. Previously the create refused a VPC network and required a two-step path: create the VM on a Private Backbone network, then attach the VPC network with a `cloudtemple_public_cloud_vm_network_adapter` resource. The block's `ip_address` argument becomes meaningful at the same time: on a VPC network it registers that address as the adapter's static IP, and omitting it lets the platform assign one. The former restriction was a provider-side decision, not an API limitation; it was retired against live evidence gathered from the VM Instances API (#376).

BUG FIXES :

  * `cloudtemple_compute_virtual_machine`: a create that fails **after** the platform accepted the request no longer leaves the virtual machine outside the Terraform state. The deployment request answers with an activity id, and from that moment a virtual machine may exist; until now any later failure — an activity that stalls and never completes, a transient network error while polling, a cancelled apply — returned an error with no resource id, so Terraform recorded nothing. The virtual machine existed, was billable, and could be reached by neither `terraform apply` nor `terraform destroy`: only a manual deletion in the console. The provider now recovers the virtual machine's identity from the activity, which publishes it as soon as the object is materialised (well before the activity completes), and records it in the state as **tainted** — so `terraform destroy` removes it and `terraform apply` replaces it, with no manual cleanup — and if you verify the virtual machine is in fact complete, `terraform untaint` keeps it and a re-apply converges its configuration instead of recreating it. Identity is adopted only on unambiguous evidence: exactly one virtual machine designated by the activity, confirmed by a read-back to exist, to carry the name that was requested and not to be a template, and never the source virtual machine of a clone. A virtual machine the platform reports as missing is re-read before that absence is believed, because this API has eventual-consistency windows right after a write and a single not-found would otherwise send the operator away while the machine materialises unattended. When no such evidence exists the provider records nothing and the error names the activity, the requested virtual machine name and the `terraform import` command to recover, and asks for confirmation before re-applying. This covers all four create modes (clone, content library, marketplace item, from scratch) (#527).
  * The client no longer aborts a long-running operation on a transient network timeout. A DNS resolution timeout or a connection-level (dial, read, write) timeout is now retried within the existing bounded budget, instead of being treated as a permanent failure. This is classified before the generic context checks, because since Go 1.23 such a timeout raised by the dialer's own deadline unwraps to an error that `errors.Is` matches against `context.DeadlineExceeded` — checking the context first classified the very error this fixes as permanent — previously a sub-second DNS hiccup while polling an activity failed the whole operation, even though the platform kept working, and a DNS blip was treated more harshly than a connection reset, which was already retried. The configured per-request deadline stays permanent and is still never retried (#527).

# 1.11.0 (July 31st, 2026)

UPGRADE NOTES :

  * ⚠️ **Public Cloud VM Instances — check which image endpoint your API serves before upgrading.** The VM Instances API has renamed its OS-image catalogue from `GET /vm_instances/v1/templates` to `GET /vm_instances/v1/images`, and this release follows that rename (see BREAKING CHANGES below). The two provider generations target different paths: releases up to 1.10.0 call `/templates`, and 1.11.0 calls `/images`. On the Cloud Temple production endpoint `shiva.cloud-temple.com`, a read-only probe run on July 31st, 2026 observed `/templates` answering HTTP 404 — the same answer as a path that does not exist — while `/images` answered HTTP 403, consistent with an entitlement answer on a path that is served. Against that endpoint the pre-1.11.0 image surface no longer resolves, and upgrading is the way forward. If you reach the API through a different endpoint, confirm which of the two paths it serves before upgrading. Either way your configuration must be updated (see BREAKING CHANGES below); a VM already in state is migrated automatically and is **not** recreated.
  * The two new storage-type filters `availability_zone_id` and `instance_family_id` require a VM Instances API version that actually filters `GET /vm_instances/v1/storage_types`. The provider validates your inputs — both ids must exist, and the pair must be compatible when the availability zone advertises its compatible families — but it cannot prove the server applied the filters: an API version that does not implement them ignores the query parameters silently and returns the **full, unfiltered catalogue**. Verify against your target API before relying on these filters to narrow a catalogue (#513).
  * The new `sku` and `skus` pricing attributes degrade cleanly: against a VM Instances API version that does not return them, the block is simply empty. No action required (#506, #507).
  * `cloudtemple_object_storage_bucket` now refreshes `access_type` from the API. A bucket whose access type was changed out-of-band in the console will show a one-time reconciling diff on the first plan after the upgrade. This is expected — review it before applying (#490).

BREAKING CHANGES :

  * The Public Cloud VM Instances OS-image catalogue is now exposed as `image` instead of `template`, matching the renamed VM Instances API endpoint (`GET /vm_instances/v1/images`). This is a breaking rename with no backward-compatible alias:
    * the `cloudtemple_public_cloud_vm_template` and `cloudtemple_public_cloud_vm_templates` data sources are renamed to `cloudtemple_public_cloud_vm_image` and `cloudtemple_public_cloud_vm_images`; their `template_type` attribute becomes `image_type`, and the `templates` list attribute becomes `images`;
    * on the `cloudtemple_public_cloud_vm_instance` resource, the `template_id` argument is renamed to `image_id` and the computed `template_name` attribute to `image_name`;
    * on the `cloudtemple_public_cloud_vm_instance` and `cloudtemple_public_cloud_vm_instances` data sources, the computed `template` block is renamed to `image`.

    Existing state is migrated automatically by a schema state upgrader (v0 → v1) that renames the stored `template_id`/`template_name` keys to `image_id`/`image_name`, so a VM already in state is NOT destroyed or recreated. You MUST still update your configuration: rename `template_id` → `image_id` in every `cloudtemple_public_cloud_vm_instance` block, and update any reference to the renamed data sources and attributes. Requires a VM Instances API version that serves `/vm_instances/v1/images` (#510).

ENHANCEMENTS :

  * `cloudtemple_public_cloud_vm_storage_type` and `cloudtemple_public_cloud_vm_storage_types`: the data sources accept two new optional filters, `availability_zone_id` and `instance_family_id`, narrowing the storage-type catalogue to an availability-zone/instance-family pair (on the singular data source, they narrow the catalogue in which `id`/`name` is resolved). The API requires them as a pair: setting only one is rejected at plan time. The provider also verifies that both ids exist — and, when the zone advertises its compatible families, that the pair is compatible — failing with a clear error instead of silently returning an unfiltered catalogue (the API ignores unknown filter values). Requires a VM Instances API version that filters `/vm_instances/v1/storage_types` (#513).
  * The `cloudtemple_public_cloud_vm_storage_type` and `cloudtemple_public_cloud_vm_storage_types` data sources now expose the priced `sku` object the VM Instances API returns on each storage type: `sku.name`, `sku.price`, `sku.unit`, `sku.description` and `sku.description_en` (all read-only). The `sku` block is empty when the API returns no SKU for a given storage type. This requires a VM Instances API version that returns `StorageType.sku`; against an older API the block is simply empty (#507).
  * `cloudtemple_public_cloud_vm_instance_family` and `cloudtemple_public_cloud_vm_instance_families`: the data sources now expose the priced billing SKUs of each instance family through a new read-only `skus` attribute — a list of objects with `name`, `price`, `unit`, `description` and `description_en` — covering the on-demand per-vCPU and per-GiB-of-RAM pricing returned by the VM Instances API (#506). The SKUs are sorted by `name` so the list order is stable across reads.

BUG FIXES :

  * `cloudtemple_object_storage_bucket`: the resource now refreshes `access_type` from the API, so a change made out-of-band in the Cloud Temple console (for example `custom` -> `private`) is detected as drift instead of staying invisible to `terraform plan` (#490). Previously the read path never wrote `access_type` back to the state, so console-side changes were silently ignored. Existing states whose console value has already diverged will show a one-time reconciling diff on the next plan — the expected behaviour, letting `terraform apply` realign the intended value. The `cloudtemple_object_storage_bucket` and `cloudtemple_object_storage_buckets` data sources now also expose `access_type`.
  * `cloudtemple_compute_iaas_opensource_virtual_machine`: a VM deployed with `cloud_init` no longer captures the platform's cloud-init config drive ("XO CloudConfigDrive", attached read-write by the platform during the deploy) as a managed `os_disk`, which made every subsequent plan propose to remove that block (permanent drift). The create now excludes the drive (and fails closed if the listing is ambiguous), and a create from a source image that itself carries the reserved disk name is rejected upfront. States already polluted by earlier versions keep planning normally: the refresh emits a warning explaining that applying the removal diff only cleans the Terraform state — the provider never detaches, renames or resizes the drive on the platform. The name "XO CloudConfigDrive" is now rejected as a user-declared `os_disk.name` (reserved by the platform) (#488).

# 1.10.0 (July 17th, 2026)

NEW FEATURES :

  * Added resource `cloudtemple_public_cloud_vm_instance` to manage a Public Cloud VM instance: create, start/stop (`power_state`), rename, change the backup policy, resize `cpu`/`memory` and grow the OS disk (`os_disk.size_gb`) — resize and OS disk growth require the VM to be stopped.
  * Added resource `cloudtemple_public_cloud_vm_disk` to manage a data disk attached to a Public Cloud VM instance: create, grow-only extend and delete (extend requires the VM to be stopped; delete stops a running VM automatically). Import with `<virtual_machine_id>/<disk_id>`.
  * Added resource `cloudtemple_public_cloud_vm_snapshot` to manage a snapshot of a Public Cloud VM instance (`name` is immutable). Import with `<virtual_machine_id>/<snapshot_id>`.
  * Added resource `cloudtemple_public_cloud_vm_network_adapter` to manage a network adapter attached to a Public Cloud VM instance. Changing `network_id` requires the VM to be stopped (deleting stops a running VM automatically); `ip_address` is only honoured on VPC networks; `device_index` is immutable. Import with `<virtual_machine_id>/<network_adapter_id>`.
  * Added datasource `cloudtemple_public_cloud_vm_instance` to retrieve a VM instance by `id`.
  * Added datasource `cloudtemple_public_cloud_vm_instances` to list the tenant's VM instances (filterable by name, status, availability zone or instance family).
  * Added datasource `cloudtemple_public_cloud_vm_disks` to list the disks of a VM instance.
  * Added datasource `cloudtemple_public_cloud_vm_snapshots` to list the snapshots of a VM instance.
  * Added datasource `cloudtemple_public_cloud_vm_network` to retrieve a network by `id` or by `name`.
  * Added datasource `cloudtemple_public_cloud_vm_networks` to list the network catalogue of the tenant.
  * Added datasource `cloudtemple_public_cloud_vm_region` to retrieve a region by `id` or by `name`.
  * Added datasource `cloudtemple_public_cloud_vm_regions` to list the regions of the tenant.
  * Added datasource `cloudtemple_public_cloud_vm_availability_zone` to retrieve an availability zone by `id` or by `name`.
  * Added datasource `cloudtemple_public_cloud_vm_availability_zones` to list the availability zones of the tenant.
  * Added datasource `cloudtemple_public_cloud_vm_flavor` to retrieve a flavor (vCPU/RAM sizing pair) by `id` or by `name`.
  * Added datasource `cloudtemple_public_cloud_vm_flavors` to list the flavors of the tenant (filterable by instance family).
  * Added datasource `cloudtemple_public_cloud_vm_instance_family` to retrieve an instance family by `id` or by `name`.
  * Added datasource `cloudtemple_public_cloud_vm_instance_families` to list the instance families of the tenant.
  * Added datasource `cloudtemple_public_cloud_vm_storage_type` to retrieve a storage type by `id` or by `name`.
  * Added datasource `cloudtemple_public_cloud_vm_storage_types` to list the storage types of the tenant.
  * Added datasource `cloudtemple_public_cloud_vm_template` to retrieve a template (OS image) by `id` or by `name`.
  * Added datasource `cloudtemple_public_cloud_vm_templates` to list the templates of the tenant.
  * Added datasource `cloudtemple_public_cloud_vm_backup_policy` to retrieve a backup policy by `id` or by `name`.
  * Added datasource `cloudtemple_public_cloud_vm_backup_policies` to list the backup policies of the tenant.
  * Added datasource `cloudtemple_public_cloud_vm_quota` to retrieve the tenant's quota (limits and current usage).
  * Added datasource `cloudtemple_public_cloud_vm_task` to retrieve a diagnostic task by `id`.
  * Added datasource `cloudtemple_public_cloud_vm_tasks` to list diagnostic tasks (optionally scoped to a VM).

# 1.9.0 (July 8th, 2026)

UPGRADE NOTES :

  * ⚠️ **Compute API >= v1.144.0 required.** Since this release, Compute reads (VMware and OpenIaaS) rely on the API returning HTTP 404 for an absent resource and reserving 403 for genuine access-denied; Compute API v1.144.0 is the first version that honours this contract. Against an older Compute API (which returns 403 for an absent resource), an absent or deleted compute resource surfaces as an "access denied" error instead of being treated as removed — a loud failure, never silent state loss. Do not deploy this provider release against a Compute API older than v1.144.0. (Backup, Marketplace and VPC already honour the 404 contract.)

NEW FEATURES :

  * Added datasource `cloudtemple_vpc_vpc`.
  * Added datasource `cloudtemple_vpc_vpcs`.
  * Added datasource `cloudtemple_vpc_private_network`.
  * Added datasource `cloudtemple_vpc_private_networks`.
  * Added datasource `cloudtemple_vpc_static_ip`.
  * Added datasource `cloudtemple_vpc_static_ips`.
  * Added datasource `cloudtemple_vpc_floating_ip`.
  * Added datasource `cloudtemple_vpc_floating_ips`.
  * Added resource `cloudtemple_vpc_static_ip` to allocate and manage a static IP on a VPC private network, bound to a network-adapter MAC address. Create, update and delete are asynchronous and fail closed: the resource never silently orphans a created IP nor drops a still-present one from the state (every destructive decision is confirmed against a strict, complete listing of the private network), only `custom` static IPs (the ones it allocates) are manageable, and the MAC address is canonicalised so a config written in an equivalent form never shows a perpetual plan.
  * Added resource `cloudtemple_vpc_floating_ip` to provision and manage a floating (public) IP. Provisioning is asynchronous and the billable IP is never silently orphaned; destroying the resource deprovisions the IP only once a strict read proves it unbound and a positive absence check confirms its removal — destroying a floating IP that is still bound to a static IP is refused with an actionable error. Binding to a static IP is read-only on this resource.
  * Added resource `cloudtemple_vpc_floating_ip_binding` to bind/unbind a floating (public) IP to a static IP — the day-to-day "expose a VM publicly" action. The binding is reversible by construction (the floating IP is provisioned separately and is left intact on destroy); creating it refuses to clobber a floating IP already bound elsewhere, and both create and destroy confirm the outcome by a strict by-id read that tells an omitted association apart from a genuine one — so the binding is never silently clobbered, orphaned, or dropped on inconclusive evidence.

ENHANCEMENTS :

  * Added `ip_address` to resource `cloudtemple_compute_iaas_opensource_network_adapter`. When the adapter's `network_id` is a VPC-backed network, this assigns the adapter's VPC static IP to a chosen address (and relocates it in place on change); if omitted the platform auto-assigns one. The assigned address is read back into the state — resolved by MAC, as the platform does not echo it on the adapter object — so the plan converges, and destroying the adapter releases the static IP. Setting it while `network_id` is not VPC-backed is rejected.
  * Added `ip_address` to resource `cloudtemple_compute_network_adapter` (VMware). When the adapter's `network_id` is a VPC-backed network, this assigns the adapter's VPC static IP to a chosen address (and relocates it in place on change); if omitted the platform auto-assigns one. The assigned address is read back into the state — resolved by MAC, as the platform does not echo it on the adapter object — so the plan converges, and destroying the adapter releases the static IP. Setting it while `network_id` is not VPC-backed is rejected.

BUG FIXES :

  * Fixed a possible provider crash (nil-pointer panic) when reading the `cloudtemple_object_storage_bucket`, `cloudtemple_object_storage_storage_account` or `cloudtemple_backup_metrics` datasource for a target that does not exist or that the token is not allowed to read. The underlying client returned an empty result for such a not-found read, which the datasources dereferenced without a guard; they now return an actionable error instead of panicking.
  * Fixed a possible provider crash (nil-pointer panic) on `cloudtemple_compute_virtual_machine` update and destroy when the virtual machine could not be read (it no longer exists or the token is not allowed to read it). The operation now fails closed with an actionable error instead of panicking.
  * Backup, Marketplace and VPC reads now surface a genuine HTTP 403 as an explicit "access denied" error instead of silently treating it as "not found". This relies on the API's not-found contract for these services (an absent resource returns 404, and 403 means access denied), so a forbidden read can no longer be mistaken for an absent resource and risk a wrong state drop.
  * Compute reads (VMware and OpenIaaS) now likewise surface a genuine HTTP 403 as an explicit "access denied" error instead of silently treating it as "not found", and only a definitive 404 is treated as absent — so a forbidden read can no longer be mistaken for an absent resource and risk a wrong state drop. This requires Compute API >= v1.144.0 (see UPGRADE NOTES).
  * Fixed a silent, destructive shrink on resource `cloudtemple_compute_virtual_machine`: omitting `memory`, `cpu` or `num_cores_per_socket` from the configuration of an already-managed VM no longer plans a resize to the former schema defaults (32 MiB / 1 vCPU / 1 core-per-socket). These three attributes are now `Optional + Computed` (the live value is read back from the platform when omitted, instead of forcing a default the SDK cannot tell apart from an unset field) and reject an explicit `0`. They remain required when deploying a VM from scratch (`guest_operating_system_moref`), where they are sent verbatim to the create API; clone, content-library and marketplace deployments keep inheriting them from the source. An update also never pushes a `0` for these fields — an omitted value is resolved from the live VM rather than shrinking it.
  * Resource `cloudtemple_compute_virtual_machine` no longer fails an update with "Memory hot plug is not supported" (and similar) when changing `memory`, `cpu` or `num_cores_per_socket` — or toggling `memory_hot_add_enabled` / `cpu_hot_add_enabled` — on a powered-on VM that cannot apply the change while running. The sizing/hardware update is now sent only when a field actually diverges from the live VM (no more unconditional full PATCH), and a change that requires a restart is, by default, refused at plan time with an actionable message. A new `allow_vm_restart` attribute (default `false`) lets the provider power-cycle the VM to apply such a change (power off → update → power back on); a change made together with `power_state = "off"` is applied while the VM is being powered down and needs no opt-in. On a failed power-cycle the provider makes a best-effort attempt to power the VM back on and always surfaces an explicit error.
  * Resource `cloudtemple_compute_virtual_machine` now refuses an `os_disk.capacity` shrink at plan time with an actionable error, instead of issuing a disk update that vSphere rejects with an opaque "Invalid operation" activity and that an unchanged config then re-attempts on every apply. vSphere cannot shrink a virtual disk: a `capacity` below the disk's current live size is rejected before any API call (checked again at apply against the live disk), and `capacity` must be `>= 1`. An omitted `capacity` still adopts the live size, and growing the disk is unaffected.
  * Hardened the `cloudtemple_backup_iaas_opensource_policies` datasource against the platform endpoint (`GET /backup/v1/open_iaas/policies`) intermittently hanging for minutes: that read now carries a short, bounded per-request timeout (default 30s, overridable via `CLOUDTEMPLE_FAST_READ_TIMEOUT` in seconds, `0` disables it) and is retried when it fires, so a transient hang resolves on a fast retry and a persistent one fails quickly with an actionable error instead of stalling a `plan`/`apply` under the generic 10-minute request ceiling. Only this read opts in — every other call is unchanged — and a genuine context cancellation (a `terraform` interrupt) is never retried.
  * Hardened resource `cloudtemple_compute_iaas_opensource_virtual_machine` against a silently-skipped sizing update (doctrine "PATCH only diffs"): the provider now re-asserts an explicitly changed `memory`, `cpu` or `num_cores_per_socket` even when the live API already reports the desired value (a prior update may have been acknowledged by the platform without materialising), and it reads the virtual machine back after the update to fail closed when a patched value did not actually take effect — instead of trusting the activity acknowledgement and drifting silently. This is a defensive retry plus a materialisation check against the API-reported value; it does not fire on create (so it never reintroduces redundant updates), and a platform that reports the desired value while the guest still runs the old one cannot be detected here.

# 1.8.0 (June 26th, 2026)

SECURITY :

  * Replaced the archived `github.com/dgrijalva/jwt-go` dependency with the maintained fork `github.com/golang-jwt/jwt/v4` (CVE-2020-26160).
  * Updated `google.golang.org/grpc` to v1.79.3 (CVE-2026-33186), `golang.org/x/crypto` to v0.46.0 (CVE-2025-22869, CVE-2025-47914, CVE-2025-58181), `golang.org/x/net` to v0.48.0 (CVE-2025-22870, CVE-2025-22872) and `github.com/cloudflare/circl` to v1.6.3 (CVE-2025-8556, CVE-2026-1229).

BUG FIXES :

  * Fixed a permanent plan drift (`uefi -> null`) on `boot_firmware` for marketplace virtual machines: the property is now `Computed` on resource `cloudtemple_compute_iaas_opensource_virtual_machine`.
  * Fixed a bug causing resource `cloudtemple_compute_iaas_opensource_virtual_machine` to push redundant network adapter and disk updates right after a marketplace deployment. OS devices are now reconciled against the live API state after creation and only real divergences are pushed.
  * Fixed a bug causing resource `cloudtemple_compute_iaas_opensource_virtual_machine` to send an unconditional full-properties update on every apply. Properties are now only patched when they actually diverge from the live API state, and `secure_boot`, `num_cores_per_socket` and `boot_firmware` are only sent when explicitly configured (an explicit `num_cores_per_socket = 0` is rejected at plan time).
  * Fixed a bug causing an explicit `tx_checksumming = false` to never be sent to the API on resources `cloudtemple_compute_iaas_opensource_virtual_machine` and `cloudtemple_compute_iaas_opensource_network_adapter`.
  * Fixed a bug causing `tx_checksumming` to be pushed from resource `cloudtemple_compute_iaas_opensource_virtual_machine` when it was not explicitly configured.
  * Fixed a bug causing the cloud-init config drive (`XO CloudConfigDrive`) to be captured as a managed `os_disk` at creation on resource `cloudtemple_compute_iaas_opensource_virtual_machine`, producing a permanent removal drift.
  * Hardened the OS-disk flatten helpers of resource `cloudtemple_compute_iaas_opensource_virtual_machine` against a nil disk (the API maps a deleted/forbidden disk to nil): a nil disk is now skipped instead of being dereferenced, so refreshing a VM whose OS disk disappeared out-of-band can never panic. Defense-in-depth on top of the existing strict read handling; the same guard ships as hotfix `v1.7.2` (#320).
  * Fixed OpenIaaS network adapter operations failing permanently when the platform reported a transient failure ("None of the workers were able to respond"): such operations are now retried with a bounded budget (3 attempts). The update payload is rebuilt against the live adapter before every retry. A failed create cleans up the half-created adapter it references before retrying — under strict evidence (the adapter must be confirmed present on the virtual machine), and an unconfirmed cleanup aborts the retry instead of risking a duplicate. The resource id is only ever seeded from a successful creation.
  * Fixed a bug causing an in-progress operation to be reported as failed when a transient error (429, 5xx or a transport failure) occurred while polling its activity status. Transient read failures are now retried with a bounded consecutive budget, and the one-time tolerance for an activity not yet visible is independent of those retries.
  * Fixed resources `cloudtemple_compute_iaas_opensource_replication_policy` and `cloudtemple_compute_iaas_opensource_virtual_disk` being dropped from the Terraform state when a transient API error occurred during refresh, which made the next apply create a duplicate. More generally, the deletion of an OpenIaaS resource (virtual machine, virtual disk, network adapter, replication policy) is now only accepted after a strict, complete listing confirms the absence: an access-denied answer can never silently remove a resource from the state, and a disk or adapter that was detached or moved platform-side is reported as drift instead of being treated as deleted.
  * Fixed resource `cloudtemple_iam_personal_access_token` erasing `secret_id` from the state on refresh (the API only returns the secret at creation).
  * Fixed resource `cloudtemple_iam_personal_access_token` being silently removed from the Terraform state on an unconfirmed read. The IAM API maps both an absent token and a transient server error to the same response, so a transient failure (or a credentials/scope change) could drop the token from the state and trigger its recreation on the next apply, rotating its secret and potentially leaving the previous credential live. The resource is now never auto-removed on such a read: its liveness is confirmed against a strict token listing, and otherwise the read fails closed with an actionable diagnostic, leaving the state untouched.
  * Fixed resources `cloudtemple_compute_virtual_machine`, `cloudtemple_compute_virtual_disk`, `cloudtemple_compute_network_adapter` and `cloudtemple_compute_virtual_controller` being silently removed from the Terraform state when a read returned an access-denied or otherwise inconclusive answer (the client maps HTTP 403 to "not found"). These resources are now never auto-removed on such a read: their liveness is confirmed against a strict, scoped listing, and otherwise the read fails closed with an actionable diagnostic, leaving the state untouched.
  * Fixed resources `cloudtemple_object_storage_bucket` and `cloudtemple_object_storage_storage_account` being silently removed from the Terraform state when a read returned an access-denied or otherwise inconclusive answer (the client maps HTTP 403 to "not found"). These resources are now never auto-removed on such a read: their existence is checked against a strict listing, and the read fails closed with an actionable diagnostic, leaving the state untouched.
  * Fixed resource `cloudtemple_compute_virtual_machine` re-sending the full `boot_options` block (including values merely inherited from the live state) on every update. The block is now only sent when explicitly configured, and each of its attributes only when explicitly set (explicit zeros stay expressible; `firmware` is validated as `bios`/`efi` at plan time; a block with no configured attribute sends nothing).
  * Fixed datasources `cloudtemple_compute_iaas_opensource_pools`, `cloudtemple_compute_iaas_opensource_virtual_machine`, `cloudtemple_compute_iaas_opensource_virtual_machines`, `cloudtemple_compute_iaas_opensource_virtual_disk` and `cloudtemple_compute_iaas_opensource_virtual_disks` failing at read time with an `Invalid address to set` error: the schemas now declare every attribute emitted by the flatten helpers.
  * Fixed datasources `cloudtemple_compute_virtual_machine` and `cloudtemple_compute_virtual_machines` failing systematically at read time with `extra_config: '': source data must be an array or slice, got map` (reported since provider 1.6.1), which made both datasources unusable. `extra_config` is now exposed as a map of key to value — consistent with the `cloudtemple_compute_virtual_machine` resource and the actual API shape — instead of a list of `{key, value}` objects. Upgrade note: a configuration that referenced the previous list shape (e.g. `extra_config[0].key`) must switch to map access (e.g. `extra_config["disk.enableUUID"]`).
  * Fixed error paths that could leave a virtual machine powered off after a provider-initiated shutdown on resource `cloudtemple_compute_iaas_opensource_virtual_machine`: the provider now restores the power state on failure (best effort, targeting the pre-shutdown host) and reports the outcome in the error.
  * Fixed Terraform states polluted by pre-1.8.0 creations that captured the cloud-init config drive (`XO CloudConfigDrive`) as a managed `os_disk`: the refresh now drops the drive from the state — with an explicit warning and only under strict live evidence (exact XO name and read-only attachment to this virtual machine) — which stops the permanent removal drift for existing clients. Ambiguous disks stay in the state. No platform-side change is ever made.
  * Fixed a crash (nil dereference) during refresh when an `os_disk` or `os_network_adapter` referenced in the state no longer exists platform-side: the deleted device is now dropped from the state so the next plan reflects reality. The deletion is confirmed by a second independent read (the VM-scoped device listing) before any state entry is dropped, so an access-denied answer can never silently shrink the state.
  * Fixed a crash (nil dereference) on `terraform apply` (update) and `terraform destroy` of resource `cloudtemple_compute_iaas_opensource_virtual_disk` when the disk no longer exists platform-side or its read is access-denied (the client maps HTTP 403 to a nil read). Update and Delete now guard the nil read before dereferencing the disk's attachments: an update refuses to mutate blindly with an actionable diagnostic, and a destroy is treated as already satisfied only when the deletion is confirmed by independent strict listings — a forbidden-but-existing disk is never silently dropped from the state (never-orphan, symmetric with the read path). Same class as the `os_disk` crash fixed in `v1.7.2` (#320), but on the standalone virtual-disk resource (#325).
  * Fixed datasource `cloudtemple_iam_features` being able to fail at read time with an `Invalid address to set` error, which would make the whole datasource unusable, if the feature tree were ever nested deeper than the schema declares (a sub-feature below the deepest declared level emitting a `subfeatures` key the schema does not declare). The flatten is now bounded to the schema's declared nesting depth: any deeper sub-features are truncated — the datasource stays readable — and a warning is emitted, instead of breaking the read. The real feature catalog is only two levels deep, so current outputs are unchanged.
  * Fixed resource `cloudtemple_compute_iaas_opensource_virtual_machine` hanging at create when no `backup_sla_policies` were configured. The create issued an unconditional backup-SLA assignment, and an empty-list assign produces an activity the platform can leave stuck in "Waiting" indefinitely, blocking the apply until timeout (and, if hard-cancelled, leaving a virtual machine created platform-side but absent from the Terraform state). Assigning an empty policy list to a freshly created virtual machine has no effect, so it is now skipped; a non-empty list is assigned as before.
  * Fixed resource `cloudtemple_compute_iaas_opensource_virtual_machine` silently ignoring a `host_id` change meant to migrate a running VM to another host in the same pool: the apply reported `Modifications complete` while the VM never moved, and every subsequent plan replayed the same `host_id` change (an endless apply loop). The provider now performs the intra-pool live migration through the dedicated relocate API when `host_id` genuinely changes on a running VM, waits for the migration activity, and verifies the VM actually converged onto the requested host — failing with an explicit diagnostic otherwise, instead of ever reporting a false success. `host_id` is acted upon only when it is explicitly configured (a value merely computed from the live API is never treated as a migration request), and a `host_id` change that would leave the VM powered off is rejected up front, before any change is made (intra-pool host placement requires a running VM and a powered-off VM has no stable resident host; keep `power_state = "on"`).
  * Fixed resource `cloudtemple_compute_iaas_opensource_virtual_machine` powering a VM back on (a `power_state` change, or a reboot forced by a disk/network-adapter update) onto a possibly-stale host taken from the Terraform state when `host_id` is not configured: under `terraform apply -refresh=false` after the platform had migrated the VM out-of-band, the power-on could silently move the VM to that stale host. The power-on now targets the **live** current host (for a provider-initiated reboot, the host the VM was running on, preserved across the reboot) when `host_id` is not configured, and the user's host when it is; a live-read failure surfaces an explicit error instead of falling back to the stale state value.

IMPROVEMENTS :

  * Marketplace deployments now send `networkAdapterName` in the network data mapping (the deprecated `sourceNetworkName` is kept for compatibility).

MISCELLANEOUS :

  * The provider is now built with Go 1.24 (required by the updated dependencies).
  * The continuous integration now runs a platform-independent safety net on every pull request: formatting and static-analysis checks, the state-safety unit-test suites, a datasource schema-vs-flatten validation and a write-guard registry for the `Optional`+`Computed` booleans.
  * The datasource schema-vs-flatten CI validation now covers every datasource. It is driven by a reflection-based non-zero object filler and a coverage registry checked against the provider's datasource map: a newly added datasource must be either covered or explicitly listed as a known gap, so the read-breaking class behind #241/#243 cannot silently regain ground.
  * Refreshed the repository README (build requirements, Terraform Registry links, usage example).
  * Removed a broken CI workflow left over from the provider template.
  * Added a schema golden gate: a committed, deterministic snapshot of the full declared provider schema contract (every resource and datasource, recursively into nested blocks: types, `Required`/`Optional`/`Computed`/`ForceNew`/`Sensitive`, `MinItems`/`MaxItems`/`ConfigMode`, primitive `Default` values, the presence of state/normalization functions and validators, plan constraints, the explicit `Elem` kind, `SchemaVersion`, `StateUpgrader` versions and types, and `CustomizeDiff` presence) checked by a CI test that fails on any divergence. Any change to the contract that an existing client's Terraform state depends on must be seen and explicitly justified by a human before the golden is regenerated; the regenerate path is refused in CI. This freezes the declared contract; runtime behaviour and the live API shape stay covered by the other test layers.

# 1.7.2 (June 15th, 2026)

BUG FIXES :

  * Fixed a remaining nil pointer crash during `terraform plan` when refreshing a `cloudtemple_compute_iaas_opensource_virtual_machine` whose OS disk was deleted or became forbidden out-of-band (the disk reads back as nil). Completes the partial 1.7.1 fix. (#320)

# 1.7.1 (April 15th, 2026)

BUG FIXES :

  * Fixed a bug causing the provider to crash when an osDisk is not found.

# 1.7.0 (April 3rd, 2026)

IMPROVMENTS :

  * Added property `allow_vm_restart` on resource `cloudtemple_compute_iaas_opensource_virtual_machine`. (Default: true)
    - This new property will avoid any virtual machine restart without user's consent.
    - It is necessary to allow virtual machine restart in order to updated the following properties :
      - `ram`
      - `cpu`
      - `num_cores_per_socket`
      - `os_disk.size`
      - `os_disk.name`
      - `os_network_adapter.mac_address`
      
  * Deprecated property `os_disk.connected` on resource `cloudtemple_compute_iaas_opensource_virtual_machine`.
  * Deprecated property `os_network_adapter.attached` on resource `cloudtemple_compute_iaas_opensource_virtual_machine`.

# 1.6.1 (March 4th, 2026)

IMPROVEMENTS :

  * Added missing properties `tenant_id` and `tenant_name`to datasources `cloudtemple_iam_personal_access_token` and `cloudtemple_iam_personal_access_tokens`.

# 1.6.0 (February 20th, 2026)

BUG FIXES :

  * Fixed a bug causing `os_disk` on resource `cloudtemple_compute_iaas_opensource_virtual_machine` to never be reconnected.

NEW FEATURES :

  * Added new `connected` property on resource `cloudtemple_compute_iaas_opensource_virtual_disk`
  * Added new `wait_for_drivers_timeout` property on resource `cloudtemple_compute_iaas_opensource_virtual_machine`.

# 1.5.5 (February 12th, 2026)
<img id="stable" src="https://badgen.net/badge/channel/stable/green" alt="Channel: stable" />

BUG FIXES :

  * Fixed a bug causing `os_network_adapter` on resource `cloudtemple_iaas_opensource_virtual_machine` to be connected to the network from the original template used.
  * Fixed a bug causing `os_network_adapter` on resource `cloudtemple_iaas_opensource_virtual_machine` to be created with `mac_address` of the network adapter from the original template used.

# 1.5.4 (February 10th, 2026)

BUG FIXES :

  * Fixed a bug causing resource `cloudtemple_compute_iaas_opensource_network_adapter` to be created disconnected by default when `attached` property was not set.

IMPROVEMENTS :

  * API field name change: `maintenance_status` has been renamed to `maintenance_mode` in the Cloud Temple Console API. For backward compatibility, both fields are available and return the same value during the transition period.
    - The `maintenance_status` field will be removed in a future version.
    - Affected datasources:
      * `cloudtemple_compute_datastore`
      * `cloudtemple_compute_datastores`
      * `cloudtemple_compute_host`
      * `cloudtemple_compute_hosts`
      * `cloudtemple_compute_iaas_opensource_storage_repositories`

  * Other deprecated fields have been removed from the following datasources :
      * `cloudtemple_compute_content_library`
        - `type` property removed.
      * `cloudtemple_compute_content_libraries`
        - `type` property removed.
      * `cloudtemple_compute_content_library_item`
        - `stored` property removed.
      * `cloudtemple_compute_content_library_items`
        - `stored` property removed.
      * `cloudtemple_compute_iaas_opensource_virtual_machine`
        - `tools` property removed, replaced by `pv_drivers` and `management_agent`.

MISCELLANEOUS :

  * Moved `os_disk` and `os_network_adapter` handle process in the `cloudtemple_compute_iaas_opensource_virtual_machine` resource to improve it's lifecycle.
  * Minor changes.

# 1.5.3 (December 16th, 2025)

BUG FIXES :

  * Fixed a bug causing resources `cloudtemple_compute_iaas_opensource_virtual_disk` and `cloudtemple_compute_iaas_opensource_network_adapter` to be detected as `os_disk` and `os_network_adapter`.

## 1.5.2 (December 3rd, 2025)

BUG FIXES :

  * Fixed a bug causing `cloudtemple_compute_iaas_opensource_network_adapter` creation to fail with "Must be a MAC address" error when MAC address is not explicitly specified.

## 1.5.1 (November 25th, 2025)

BUG FIXES :

  * Fixed a bug causing `cloudtemple_compute_iaas_opensource_virtual_machine` creation to fail due to missing `disabled` option in `high_availability' property.

## 1.5.0 (November 18th, 2025)

NEW FEATURES :
  * Added resource `cloudtemple_object_storage_bucket`.
  * Added resource `cloudtemple_object_storage_storage_account`.
  * Added resource `cloudtemple_object_storage_global_access_key`.
  * Added resource `cloudtemple_object_storage_acl_entry`.
  * Added datasource `cloudtemple_object_storage_bucket`.
  * Added datasource `cloudtemple_object_storage_buckets`.
  * Added datasource `cloudtemple_object_storage_bucket_files`.
  * Added datasource `cloudtemple_object_storage_storage_account`.
  * Added datasource `cloudtemple_object_storage_storage_accounts`.
  * Added datasource `cloudtemple_object_storage_role`.
  * Added datasource `cloudtemple_object_storage_roles`.
  * Added datasource `cloudtemple_object_storage_acl`.

## 1.4.0 (October 30th, 2025)

NEW FEATURES :
  * Added datasource `cloudtemple_marketplace_item` used to retreive Virtual Machine Images (VMI) from the new console's marketplace.
  * Added property `marketplace_item_id` in resource `cloudtemple_compute_virtual_machine` used to deploy a virtual machine from a VMI of the Marketplace.
  * Added property `marketplace_item_id` in resource `cloudtemple_compute_iaas_opensource_virtual_machine` used to deploy a virtual machine from a VMI of the Marketplace.

## 1.3.0 (October 30th, 2025)

INFORMATIONS :

  * Promoted `v1.3.0-rc.1` from latest build to stable release. No functional changes.

## 1.3.0-rc.1 (October 9th, 2025)

IMPROVMENTS :

  * Added new resource `cloudtemple_compute_iaas_opensource_replication_policy`.
  * Added new datasource `cloudtemple_compute_iaas_opensource_replication_policy`.
  * Added new datasource `cloudtemple_compute_iaas_opensource_replication_policies`.
  * Added new property `replication_policy_id` on resource `cloudtemple_compute_iaas_opensource_virtual_machine`.

## 1.2.0-rc.1 (October 2nd, 2025)  

IMPROVEMENTS :

  * Added `os_disk` and `os_network_adapter` configuration blocks on resource `cloudtemple_compute_iaas_opensource_virtual_machine`. (Use those to reference the disks and network adapters that are emedded in the template used).
  * Improved resource `cloudtemple_compute_iaas_opensource_virtual_disk` so that it can be update in-place rather than being recreated. It can now be updated, resized, relocated, attached and detached.
  * Added properties `guestinfo.userdata`, `guestinfo.userdata.encoding`, `guestinfo.metadata`, `guestinfo.metadata.encoding` to the available extra_config keys in the resource `cloudtemple_compute_virtual_machine` resource.
  * Added property `tx_checksumming` to the resource `cloudtemple_compute_iaas_opensource_network_adapter`.

## 1.1.0-rc.1 (September 9th, 2025)

IMPROVEMENTS :

  * Added automatic state migration for `extra_config` in resource `cloudtemple_compute_virtual_machine`.
    - The `extra_config` parameter format has been changed from array of objects to a map for better usability
    - Existing Terraform states with the old format will be automatically migrated to the new format
    - Old format: `[{"key": "svga.present", "value": "TRUE"}]`
    - New format: `{"svga.present": "TRUE"}`
    - This migration is transparent and requires no user action

NEW FEATURES :

  * Added update extra config to ressource `cloudtemple_compute_virtual_machine`.
    - Supported keys: `guestinfo.ignition.config.data`, `guestinfo.ignition.config.data.encoding`, `guestinfo.afterburn.initrd.network-kargs`, `stealclock.enable`, `disk.enableUUID`, `pciPassthru.use64BitMMIO`, `pciPassthru.64bitMMioSizeGB`

## 1.0.1 (September 8th, 2025)

BUG FIXES:

  * Fixed a bug causing fails while deploying from the content library, when `power_on` parameter is set to `true`.

## 1.0.0 (September 5th, 2025)

BUG FIXES:

  * Fixed a bug causing resources `cloudtemple_compute_virtual_disk` to be imported as `os_disk` in the state of the attached `cloudtemple_compute_virtual_machine`.
  * Fixed a bug in the datasources `cloudtemple_compute_iaas_opensource_backup_policy` and `cloudtemple_compute_iaas_opensource_backup_policies`.

IMPROVEMENTS:

  * Added memoryReservation feature for virtual machines
  * Configuration parameters `os_disk` and `os_network_adapter` are now imported with the resource `cloudtemple_compute_virtual_machine` (Experimentation)
  * Standardized state management code across all datasources and resources [#155]
    - Implemented consistent data mapping patterns for all components
    - Added standardized error handling and state management
    - Unified the way data is processed and stored across resources
    - Improved error handling in API client
  * Improved provider documentation
    - Added detailed examples for all data sources and resources
    - Enhanced documentation clarity and completeness
    - Updated all resource and data source documentation with consistent formatting
    - Added new examples for iaas_opensource components
  * Refactored acceptance tests for better reliability and maintainability
    - Moved all test files to dedicated test directories
    - Standardized test patterns across all components
    - Added test coverage for iaas_opensource features
  * Added new helper functions for each resource type to improve code reusability
    - Created 40+ new helper files for better code organization
    - Implemented shared functionality for common operations
    - Reduced code duplication across similar resources

BREAKING CHANGES:

  * Removed property `mac_type` from resource `cloudtemple_compute_network_adapter`. 
    - MAC addresses are now generated whenever the `mac_address` property is not explicitly provided by the user.
    - Same behavior is now applied to the `os_network_adapter` block of the resource `cloudtemple_compute_virtual_machine`.

CODE ORGANIZATION:

  * Major structural improvements:
    - Moved all test files into dedicated test folders:
      * internal/client/tests/ for client tests
      * internal/provider/tests/ for provider tests
    - Created separate helper files for each resource type in internal/provider/helpers/
    - Standardized file organization across the codebase
  * New helper files added:
    - Added helper files for backup components
    - Added helper files for compute components
    - Added helper files for IAM components
  * Improved code modularity:
    - Separated data mapping logic into dedicated helper files
    - Centralized common functionality in helper packages
    - Standardized resource and data source implementations
    - Improved API client organization
  * Standardized data mapping patterns across all components:
    - All singular datasources now follow consistent patterns
    - Implemented standardized data mapping for iaas_opensource components
    - Added flatten pattern for nested properties
    - Unified error handling and state management across all resources

## 1.0.0-rc.3 (May 15th, 2025)

BUG FIXES:

  * Fixed a bug causing resources `cloudtemple_compute_virtual_disk` to be imported as `os_disk` in the state of the attached `cloudtemple_compute_virtual_machine`.

## 1.0.0-rc.2 (May 6th, 2025)

BUG FIXES:

  * Fixed a bug in the datasources `cloudtemple_compute_iaas_opensource_backup_policy` and `cloudtemple_compute_iaas_opensource_backup_policies`.

## 1.0.0-rc.1 (May 5th, 2025)

IMPROVEMENTS:

  * Added memoryReservation feature for virtual machines
  * Configuration parameters `os_disk` and `os_network_adapter` are now imported with the resource `cloudtemple_compute_virtual_machine` (Experimentation)
  * Standardized state management code across all datasources and resources [#155]
    - Implemented consistent data mapping patterns for all components
    - Added standardized error handling and state management
    - Unified the way data is processed and stored across resources
    - Improved error handling in API client
  * Improved provider documentation
    - Added detailed examples for all data sources and resources
    - Enhanced documentation clarity and completeness
    - Updated all resource and data source documentation with consistent formatting
    - Added new examples for iaas_opensource components
  * Refactored acceptance tests for better reliability and maintainability
    - Moved all test files to dedicated test directories
    - Standardized test patterns across all components
    - Added test coverage for iaas_opensource features
  * Added new helper functions for each resource type to improve code reusability
    - Created 40+ new helper files for better code organization
    - Implemented shared functionality for common operations
    - Reduced code duplication across similar resources

BREAKING CHANGES:

  * Removed property `mac_type` from resource `cloudtemple_compute_network_adapter`. 
    - MAC addresses are now generated whenever the `mac_address` property is not explicitly provided by the user.
    - Same behavior is now applied to the `os_network_adapter` block of the resource `cloudtemple_compute_virtual_machine`.

CODE ORGANIZATION:

  * Major structural improvements:
    - Moved all test files into dedicated test folders:
      * internal/client/tests/ for client tests
      * internal/provider/tests/ for provider tests
    - Created separate helper files for each resource type in internal/provider/helpers/
    - Standardized file organization across the codebase
  * New helper files added:
    - Added helper files for backup components
    - Added helper files for compute components
    - Added helper files for IAM components
  * Improved code modularity:
    - Separated data mapping logic into dedicated helper files
    - Centralized common functionality in helper packages
    - Standardized resource and data source implementations
    - Improved API client organization
  * Standardized data mapping patterns across all components:
    - All singular datasources now follow consistent patterns
    - Implemented standardized data mapping for iaas_opensource components
    - Added flatten pattern for nested properties
    - Unified error handling and state management across all resources

## 0.16.3 (April 4th, 2025)

BUG FIXES :

  * Fixed a bug causing the provider to wait indefinitely the result of an activity when the PAT doesn't have the `activity_read` permission. 

## 0.16.3-rc.1 (April 3rd, 2025)

MISCELLANEOUS :

  * Updated the way the ID of the `cloudtemple_compute_iaas_opensource_virtual_machine` resource is retreived from the activity.

## 0.16.2 (April 2nd, 2025)

NEW FEATURES :

  * Added import capability to resources:
    - `cloudtemple_COMPUTE_IAAS_OPENSOURCE_network_adapter`
    - `cloudtemple_iam_personal_access_token`
  
IMPROVEMENTS :

  * Added import documentation to resources:
    - `cloudtemple_backup_sla_policy_assignment`
    - `cloudtemple_compute_iaas_opensource_virtual_disk`
    - `cloudtemple_compute_iaas_opensource_virtual_machine`
    - `cloudtemple_compute_virtual_controller`
    - `cloudtemple_compute_virtual_disk`

BUG FIXES :

  * Fixed provider documentation to properly display client_id and secret_id as required fields by customizing the template

## 0.16.1 (February 27th, 2025)

NEW FEATURES :

  * Added import capability to resource `cloudtemple_compute_iaas_opensource_virtual_disk`.

IMPROVEMENTS :

  * Added automatic power cycling for `cloudtemple_compute_iaas_opensource_virtual_machine` when CPU, memory, or cores per socket are updated on a running VM.

BUG FIXES :

  * Fixed a bug in `cloudtemple_compute_iaas_opensource_virtual_disk` resource that prevented Terraform from recreating the resource when it was deleted outside of Terraform by properly setting the ID to empty when the resource is not found.

## 0.16.0 (February 18th, 2025)

NEW FEATURES :

  * Added cloud-init to resource `cloudtemple_compute_iaas_opensource_virtual_machine`.
  * Added ability to update the boot firmware of a `cloudtemple_compute_iaas_opensource_virtual_machine`.

BUG FIXES :

  * Fixed a bug causing communications with the Backup module to crash.

## 0.15.2 (January 24th, 2025)

MISCELLANEOUS :

  * Added examples and documentation about the new Open IaaS features.
  * Improved error handling of new Open IaaS datasources.

## 0.15.1 (January 23nd, 2025)

BUG FIXES :

  * Fixed a bug causing provider plugin to crash when using a datasource from iaas opensource with an ID.

NEW FEATURES :

  * Added ability to mount and unmount ISO files on `cloudtemple_compute_iaas_opensource_virtual_machine`.

## 0.15.0 (December 20th, 2024)

NEW FEATURES :

  * The following resources are now available :
    - `cloudtemple_compute_iaas_opensource_virtual_machine`
    - `cloudtemple_compute_iaas_opensource_virtual_disk`
    - `cloudtemple_compute_iaas_opensource_network_adapter`

  * The following datasource are now available :
    - `cloudtemple_compute_iaas_opensource_machine_manager`
    - `cloudtemple_compute_iaas_opensource_pool`
    - `cloudtemple_compute_iaas_opensource_host`
    - `cloudtemple_compute_iaas_opensource_network`
    - `cloudtemple_compute_iaas_opensource_storage_repository`
    - `cloudtemple_compute_iaas_opensource_template`
    - `cloudtemple_compute_iaas_opensource_virtual_machine`
    - `cloudtemple_compute_iaas_opensource_virtual_disk`
    - `cloudtemple_compute_iaas_opensource_snapshot`
    - `cloudtemple_compute_iaas_opensource_network_adapter`
    - `cloudtemple_backup_iaas_opensource_backup`
    - `cloudtemple_backup_iaas_opensource_policy`
    
## 0.14.1 (November 28th, 2024)

BUG FIXES:

  * Fixed `cloudtemple_virtual_machines` and `cloudtemple_compute_networks` datasources that were not working properly.

## 0.14.0 (October 31st, 2024)

BUG FIXES:

  * Fixed a bug causing terraform plugin to fail when an alarm is triggered on a `cloudtemple_compute_virtual_machine`.

MISCELLANEOUS:

  * Updated the role names in the documentations.
  * Cloud-init now doesn't force recreate when updated.

## 0.13.0-rc.1 (March 19th, 2024)

NEW FEATURES:

  * Added the ability to create NVME controllers.

BUG FIXES:

  * Fixed a bug causing `datastore_id` and `datastore_cluster_id` not to be imported in state when importing a `cloudtemple_compute_virtual_machine`

## 0.12.4-rc.3 (February 13th, 2024)

BUG FIXES :

  * Fixed a bug causing tags deletion to fail the process.
  * Fixed a bug causing `cloudtemple_compute_virtual_disk` creation to fail.

## 0.12.4-rc.2 (February 8th, 2024)

BUG FIXES :

  * Fixed a bug causing backup module not to find the virtual disk after running hypervisor inventory.

## 0.12.4-rc.1 (February 2nd, 2024)

BUG FIXES :

  * Fixed a bug when retreiving datastore information due to API modification.

## 0.12.3 (November 29th, 2023)

BUG FIXES :

  * Fixed a bug causing terraform to taint a healthy virtual_disk due to controller_id desynchronization in state.

## 0.12.2 (November 28th, 2023)

BUG FIXES:

  * Fixed a bug causing plugin to crash when using the datasource cloudtemple_compute_content_library_items

## 0.12.1 (November 23rd, 2023)

BUG FIXES:

  * Fixed a bug on newly released Virtual Machine Guest OS Customization feature.

## 0.12.0 (November 22nd, 2023)

NEW FEATURES:

  * Guest OS of `cloudtemple_compute_virtual_machine` can now be customized using `customize` block.

## 0.11.0 (November 15th, 2023)

NEW FEATURES:

  * Added a new parameter `expose_hardware_virtualization` on resource `cloudtemple_cirtual_machine` that enables nested hardware virtualization on the virtual machine.

MISCELLANEOUS:

  * Changed the way URL are built in the Go Http client.

BUG FIXES:

  * Fixed a bug on resource `cloudtemple_compute_virtual_disk` causing desynchronization between state and real configuration after an import.
  * Fixed a bug on resource `cloudtemple_compute_virtual_controller` causing desynchronization between state and real configuration after an import.

## 0.10.0-rc.2 (November 8th, 2023)

NEW FEATURES:

  * Resource `cloudtemple_compute_virtual_disk` can now be imported into state.

## 0.10.0-rc.1 (November 7th, 2023)

NEW FEATURES:

  * Added support of creation, management and deletion of virtual controllers through a new `cloudtemple_compute_virtual_controller` resource.

## 0.9.0-rc.1 (November 2nd, 2023)

NEW FEATURES:

  * Boot options of a virtual machine can now be modified.

## 0.8.2 (October 11th, 2023)

BUG FIXES :

  * Fixed a bug causing datasource `cloudtemple_compute_datastore_cluster` not to work.

## 0.8.1 (October 11th, 2023)

IMPROVEMENTS:

  * Added filters on data source cloudtemple_compute_virtual_switchand cloudtemple_compute_virtual_switchs
  * Added filters on data source cloudtemple_compute_networkand cloudtemple_compute_networks
  * Updated datasource cloudtemple_compute_datastore_cluster to make the filter datacenter_id mandatory

## 0.8.0 (October 4th, 2023)

NEW FEATURES:

  * Added a property `disks_provisioning_type` that overrides the provisioning types of disks present on a OVF deployed from content library.

IMPROVEMENTS:
  
  * Added `name` and `machine_manager` filters on datasource `cloudtemple_compute_content_library` and `cloudtemple_compute_content_libraries`
  * Added `name` and `content_library_id` filters on datasource `cloudtemple_compute_content_library_item` and `cloudtemple_compute_content_library_items`

BUG FIXES:

  * Updated the CreateContext of resource cloudtemple_compute_virtual_machine to make it without timeout so it doesn't fails after 20 minutes.
  * Fixed a bug causing backup module not to find the virtual machine when trying to assign an SLA policy

## 0.7.0 (September 22, 2023)

NEW FEATURES:

  * Added cloud-init support

## 0.6.1 (June 19, 2023)

BUG FIXES:

  * Fixed mistyped property on newly added 'backup_virtual_machine' controller causes virtual machines struggling to power on.

## 0.6.0 (June 16, 2023)

BUG FIXES:

  * Fixed a bug causing crashes when trying to start a `cloudtemple_compute_virtual_machine` because it has pending recommendation(s) on VMWare side.
  * Fixed wrong backup job running after `cloudtemple_compute_virtual_machine` create or update.
  * Fixed a bug causing fails when trying to create a resource `cloudtemple_compute_virtual_machine`.
  * Fixed tfstate incorrectly refreshing when updating property `backup_sla_policies` of `cloudtemple_compute_virtual_machine` from outside the provider.
  * Fixed empty recommendations causing `cloudtemple_compute_virtual_machine` not starting up.
  * Virtual machines are now inventoried by the backup server when they are created from clone or content library.
  * Fixed a bug preventing resource `cloudtemple_compute_virtual_machine` to power on when created from the CL or a Clone.
  * Fixed a bug causing preventing resource `cloudtemple_compute_virtual_machine` to be inventoried when property `backup_sla_policies` is set after creation.

IMPROVEMENTS:

  * Added property `backup_sla_policies` to resource `cloudtemple_compute_virtual_machine`, so that it can be created and started in an SNC environment.
  * `datastore_cluster_id` and `datastore_id` now conflicts each other on resource `cloudtemple_compute_virtual_disk` and at least one of them is now required.
  * Resource `cloudtemple_compute_network_adapter` is now importable.
  * Property `guest_operating_system_moref` on resource `cloudtemple_compute_virtual_machine` can now be updated.
  * Resource `cloudtemple_compute_virtual_machine` is now powered off before delete.
  * Added missing documentation on import of resource `cloudtemple_compute_virtual_machine`.
  * Implemented filters on following data_sources :
    - `cloudtemple_compute_datastore`
    - `cloudtemple_compute_datastore_cluster`
    - `cloudtemple_compute_host_cluster`
    - `cloudtemple_compute_datacenter`
    - `datastores`
    - `datastore_clusters`
    - `host_clusters`
    - `virtual_machines`
  * Implemented importation of os_disk and os_network_adapter in the resource `cloudtemple_compute_virtual_machine` when deployed from a Content Library or a Clone.
  * Added property `backup_sla_policies` on resource `cloudtemple_compute_virtual_disk`.
  * Property `guest_operating_system_moref` on resource `cloudtemple_compute_virtual_machine` can now be computed.
  * Property `backup_sla_policies` of `cloudtemple_compute_virtual_machine` is now optional.
  * Renamed data source `cloudtemple_compute_worker` to `cloudtemple_compute_machine_manager`.

## 0.6.0-rc.2 (May 24, 2023)

BUG FIXES:

  * Fixed tfstate incorrectly refreshing when updating property `backup_sla_policies` of `cloudtemple_compute_virtual_machine` from outside the provider.
  * Fixed empty recommendations causing `cloudtemple_compute_virtual_machine` not starting up.
  * Virtual machines are now inventoried by the backup server when they are created from clone or content library.

IMPROVEMENTS:

  * Property `guest_operating_system_moref` on resource `cloudtemple_compute_virtual_machine` can now be computed.
  * Property `backup_sla_policies` of `cloudtemple_compute_virtual_machine` is now optional.
  * Renamed data source `cloudtemple_compute_worker` to `cloudtemple_compute_machine_manager`.

## 0.6.0-rc.1 (April 25, 2023)

BUG FIXES:

  * Fixed a bug causing crashes when trying to start a `cloudtemple_compute_virtual_machine` because it has pending recommendation(s) on VMWare side.
  * Fixed wrong backup job running after `cloudtemple_compute_virtual_machine` create or update.
  * Fixed a bug causing fails when trying to create a resource `cloudtemple_compute_virtual_machine`.

IMPROVEMENTS:

  * Added property `backup_sla_policies` to resource `cloudtemple_compute_virtual_machine`, so that it can be created and started in an SNC environment.
  * `datastore_cluster_id` and `datastore_id` now conflicts each other on resource `cloudtemple_compute_virtual_disk` and at least one of them is now required.
  * Resource `cloudtemple_compute_network_adapter` is now importable.
  * Property `guest_operating_system_moref` on resource `cloudtemple_compute_virtual_machine` can now be updated.
  * Resource `cloudtemple_compute_virtual_machine` is now powered off before delete.
  * Added missing documentation on import of resource `cloudtemple_compute_virtual_machine`.
  * Implemented filters on following data_sources :
    - `cloudtemple_compute_datastore`
    - `cloudtemple_compute_datastore_cluster`
    - `cloudtemple_compute_host_cluster`
    - `cloudtemple_compute_datacenter`

## 0.5.0 (March 16, 2023)

BUG FIXES:

  * The `datacenter_id` replaces the `virtual_datacenter_id` argument in the `compute_virtual_machine` resource. `virtual_datacenter_id` was deprecated and has been removed.

  * The `datacenter_id` replaces the `virtual_datacenter_id` attribute in the `compute_virtual_machine` and `compute_virtual_machines` datasources. `virtual_datacenter_id` was deprecated and has been removed.

## 0.4.2 (February 3, 2023)

BUG FIXES:

  * Fixed a panic occuring in `cloudtemple_compute_virtual_machine` when an error happened while reading a virtual machine information.

## 0.4.1 (December 22, 2022)

BUG FIXES:

  * The `cloudtemple_compute_network_adapter` resource will now clean up broken network adapters when an error occurs while creating it.
  * The `cloudtemple_compute_virtual_disk` resource will now clean up broken virtual disks when an error occurs while creating it.
  * The `cloudtemple_compute_virtual_machine` resource will now clean up broken virtual machines when an error occurs while creating it.

## 0.4.0 (December 18, 2022)

IMPROVEMENTS:

  * The `cloudtemple_compute_virtual_machine` resource will now relocate the virtual machine when one of `virtual_datacenter_id`, `host_id`, `host_cluster_id`, `datastore_id` or `datastore_cluster_id` is changed instead of deleting and recreating it.

## 0.3.1 (December 13, 2022)

IMPROVEMENTS:

  * The `cloudtemple_compute_virtual_machine` resource now can have additional `deploy_options` specified when deploying an item of a content library.

## 0.3.0 (December 12, 2022)

NEW FEATURES:

  * The `cloudtemple_compute_content_library_item` datasource can now be used to read an item from the given content library.
  * The `cloudtemple_compute_content_library_items` datasource can now be used to read all items in a given content library.
  * The `cloudtemple_compute_virtual_machine` resource now supports deploying a new virtual machine from a content library item.

IMPROVEMENTS:

  * The provider now periodically logs information regarding the state of the activity or job running while waiting for them to complete.

## 0.2.2 (November 24, 2022)

IMPROVEMENTS:

  * Error messages returned while waiting for an activity to finish now give detailed information about the error.
  * The provider will now log HTTP requests and responses when [`TF_LOG`](https://developer.hashicorp.com/terraform/cli/config/environment-variables) is set to `DEBUG` or higher.

## 0.2.1 (November 24, 2022)

BUG FIXES:

  * The `triggered_alarms` attribute of the `cloudtemple_compute_virtual_machine` resource is now a list of objects with `id` and `status` attributes.
  * The `triggered_alarms` attribute of the `cloudtemple_compute_virtual_machine` and `cloudtemple_compute_virtual_machines` datasources is now a list of objects with `id` and `status` attributes.

IMPROVEMENTS:

  * The Go client used by the Terraform provider now automatically renew the API token before expiration.

## 0.2.0 (November 18, 2022)

BUG FIXES:

  * The arguments `address` and `scheme` in the provider configuration are now used properly.

NEW FEATURES:

  * The `cloudtemple_compute_virtual_machine` resource can now clone an already existing virtual machine using the `clone_virtual_machine_id` argument.
  * The `cloudtemple_backup_sla_policy_assignment` resource can now be used to associate SLA policies to a virtual machine.

## 0.1.0 (November 17, 2022)

NEW FEATURES:

  * The following resources are now available:
    - `cloudtemple_compute_network_adapter`
    - `cloudtemple_compute_virtual_disk`
    - `cloudtemple_compute_virtual_machine`
    - `cloudtemple_iam_personal_access_token`

 * The following data-sources are now available:
    - `cloudtemple_backup_job_sessions`
    - `cloudtemple_backup_job`
    - `cloudtemple_backup_jobs`
    - `cloudtemple_backup_metrics`
    - `cloudtemple_backup_sites`
    - `cloudtemple_backup_sla_policies`
    - `cloudtemple_backup_sla_policy`
    - `cloudtemple_backup_spp_server`
    - `cloudtemple_backup_spp_servers`
    - `cloudtemple_backup_storages`
    - `cloudtemple_backup_vcenters`
    - `cloudtemple_compute_content_libraries`
    - `cloudtemple_compute_content_library`
    - `cloudtemple_compute_datastore_cluster`
    - `cloudtemple_compute_datastore_clusters`
    - `cloudtemple_compute_datastore`
    - `cloudtemple_compute_datastores`
    - `cloudtemple_compute_folder`
    - `cloudtemple_compute_folders`
    - `cloudtemple_compute_guest_operating_system`
    - `cloudtemple_compute_guest_operating_systems`
    - `cloudtemple_compute_host_cluster`
    - `cloudtemple_compute_host_clusters`
    - `cloudtemple_compute_host`
    - `cloudtemple_compute_hosts`
    - `cloudtemple_compute_network_adapter`
    - `cloudtemple_compute_network_adapters`
    - `cloudtemple_compute_network`
    - `cloudtemple_compute_networks`
    - `cloudtemple_compute_resource_pool`
    - `cloudtemple_compute_resource_pools`
    - `cloudtemple_compute_snapshots`
    - `cloudtemple_compute_virtual_controllers`
    - `cloudtemple_compute_virtual_datacenter`
    - `cloudtemple_compute_virtual_datacenters`
    - `cloudtemple_compute_virtual_disk`
    - `cloudtemple_compute_virtual_disks`
    - `cloudtemple_compute_virtual_machine`
    - `cloudtemple_compute_virtual_machines`
    - `cloudtemple_compute_virtual_switch`
    - `cloudtemple_compute_virtual_switchs`
    - `cloudtemple_compute_worker`
    - `cloudtemple_compute_workers`
    - `cloudtemple_iam_company`
    - `cloudtemple_iam_features`
    - `cloudtemple_iam_personal_access_token`
    - `cloudtemple_iam_personal_access_tokens`
    - `cloudtemple_iam_role`
    - `cloudtemple_iam_roles`
    - `cloudtemple_iam_tenants`
    - `cloudtemple_iam_user`
    - `cloudtemple_iam_users`
