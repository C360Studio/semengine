# When the NATS host loses power

This page is for whoever runs SemEngine and has to choose one NATS server setting, `sync_interval`. It says what
survives when the machine running the NATS server loses power, what the setting costs, and what to do after a power cut
without it.

## What SemEngine promises

| NATS server | After a power cut |
| --- | --- |
| v2.15.4 or later, with `sync_interval: always` | Everything NATS acknowledged is still there, and the graph, its indexes and the rules' records agree with each other |
| Any other version or value, the default included | No promise: recent work can be gone, and the graph can be wrong without any sign |

By default the server acknowledges a write first and forces it to disk later, up to two minutes later. Until then the
write can exist only in the machine's memory. With `always` it forces each write to disk before it acknowledges it.

A shorter interval, such as `10s` or `1s`, loses less, but SemEngine still promises nothing: in a simulated cut at `1s`
the index was still missing rows afterwards.

With `always`, an input or a rule action that was in progress at the cut can run again, as after any restart. The promise
needs file storage and a disk that has really stored what it says it has stored. It does not cover a stream your own
program creates in memory or with `persist_mode: async`.

**A crash is a different case.** When only the NATS server or your program stops, cleanly or not, the operating system
still holds the written data and writes it out. This page is about the whole machine stopping: a power cut, a kernel
crash, or a virtual machine whose host goes down. For the rest, see
[Recovery after a restart](contract.md#recovery-after-a-restart).

## Which setting to choose

- **Turn `always` on** for a device whose data exists nowhere else, such as a field station that records its own sensors.
  Time its disk first (below).
- **Keep the default** when you can send the data again, such as an index of files or of another database. After a power
  cut, wipe the store and send it again.

## Turn it on

In the server's configuration file, inside the `jetstream` block:

```text
max_pending: 536870912
jetstream {
  store_dir: "/data"
  sync_interval: always
}
```

`max_pending` is the other server setting SemEngine needs ([why](boot.md#2-connect-and-wait-for-the-connection)).

In a Go program that runs the server inside itself, add two fields to the `server.Options` you already pass to
`server.NewServer`:

```go
opts.SyncAlways = true
opts.MaxPending = 512 << 20
```

The server reads the setting when it starts, so restart it. It can be turned on over an existing store. A configuration
reload does not apply it: the server logs `config reload not supported for SyncAlways` and keeps the old value.

To check a running server, ask its monitoring port, if it has one (`http: 127.0.0.1:8222` in the file):

```bash
curl -s http://127.0.0.1:8222/varz | jq .jetstream.config
```

`"sync_always": true` means it is on. The line is missing when it is off. `sync_interval` shows two minutes in both
cases. SemEngine cannot see the setting through its own connection, so it does not warn you.

These settings and messages were read and tried at nats-server v2.15.4; later versions are not promised.

## What it costs

Every acknowledged write waits for the disk. One changed entity that also moves a link took about 13 disk syncs, so the
time your disk needs for one sync decides the speed. Entity changes per second, at the base level with one rule:

| Disk | One sync | Stored, default | Stored, `always` | Stored and indexed, default | Stored and indexed, `always` |
| --- | --- | --- | --- | --- | --- |
| Laptop SSD (Apple M3 Pro) | 3 ms | 4,000 to 6,600 | 50 to 85 | 290 to 1,900 | 23 to 37 |
| Docker Desktop volume on that laptop | 0.34 ms | 870 to 3,100 | 85 to 520 | 40 to 415 | 21 to 142 |
| Simulated slow disk | 5 ms | not run | 28 to 36 | not run | 9 to 11 |
| Simulated slow disk | 20 ms | not run | 6 to 8 | not run | 3 |

These come from one Mac that was also doing other work. The slow disks are that Mac with a delay added to each sync. No
edge device, SD card or eMMC storage was measured, and neither was the wear that the extra syncs cause.

**Time one sync on your own device.** On Linux with GNU `dd`, in the directory that holds the NATS store:

```bash
dd if=/dev/zero of=sync.probe bs=1k count=500 oflag=dsync
rm sync.probe
```

Divide the seconds it prints by 500. The `dd` in Alpine images (BusyBox) and on macOS has no `oflag=dsync`.

Then estimate, with the sync time in seconds: about 1 ÷ (6 × sync time) changes per second stored, and about
1 ÷ (15 × sync time) stored and indexed. At 20 ms that is about 8 and 3. If your device takes in more than that, the
input queues up in its stream. Below about 1 ms a sync the estimate is too high, because the disk is no longer the only
limit. A first load takes longest: at the laptop's rates, 40,000 entities take about half an hour instead of minutes
(calculated, not run).

## After a power cut without it

**A restart that looks healthy proves nothing.** Each stream and bucket has its own sync timer, so each goes back to a
different moment. SemEngine does not compare them. In the simulations it started, reported healthy and logged no
warning about it, while:

- entities and changes that had been acknowledged were gone, and deleted entities were back;
- the index named entities that no longer existed, or missed relationships that did;
- some new inputs were dropped as already seen;
- some rules did not fire on new values, or fired a second time.

If the cut comes soon after the very first start, the configuration bucket can be lost too. The deployment then gets a new
[platform ID](../config/README.md#platform-identity), and inputs that carry the old one are not applied.

So after a power cut, do one of the two resets below: **wipe** if you can send all your data again, **reset from the
input stream** if you cannot. Both delete data, so make the copy first.

### First: copy the store and start a local server

You need the [`nats` command line tool](https://github.com/nats-io/natscli), `jq` and `bash`.

1. Stop every program that uses SemEngine, then the NATS server. Copy the server's store directory:

   ```bash
   cp -a /data /data.before-reset
   ```

2. Start the server again so that only this machine can reach it. Use your own configuration file, so your accounts and
   passwords still apply; `-a` replaces only the address in it:

   ```bash
   nats-server -c /etc/nats/nats.conf -a 127.0.0.1
   ```

   If your program runs the server inside itself and sets up no accounts, use a standalone `nats-server` of the same
   version: `nats-server -a 127.0.0.1 -js -sd /data`.

3. Check which server and account the `nats` command uses:

   ```bash
   export NATS_URL=nats://127.0.0.1:4222
   nats account info
   nats stream ls --all --names
   ```

   `Connected URL` must be the address above, and the list must show your input stream, `KV_ENTITY_STATES` and
   `KV_semengine_config_<org>_<stem>`. If one is missing, delete nothing: you are on the wrong server or account, or the
   cut took that stream.

Each reset below is a script. Save it to a file and run it with `bash`; do not paste it into a terminal. It stops at the
first command that fails. If it does not print `done`, do not start your program: stop the server, put the copy back,
and find out why before you try again. After `done`, stop this server and start your own server and program as usual.

### Wipe and send again

This keeps the configuration bucket and **deletes every other stream, bucket and object store in the NATS account,
including any that are not SemEngine's**.

```bash
set -euo pipefail
streams=$(nats stream ls --all --names)
grep -q '^KV_semengine_config_' <<<"$streams" || { echo "no configuration bucket: nothing deleted"; exit 1; }
for stream in $streams; do
  case $stream in
    KV_semengine_config_*) ;;
    *) nats stream rm -f "$stream" ;;
  esac
done
left=$(nats stream ls --all --names)
if grep -v '^KV_semengine_config_' <<<"$left"; then echo "still there: see above"; exit 1; fi
echo done
```

Then start your program and send the data again. What comes back is what you send, and rules see it as new.

The configuration bucket holds the platform ID, which is part of every entity ID, so keeping it keeps your IDs. If the
cut took that bucket, empty the store directory instead: the next start creates a new platform ID, and your producers must
use that one.

### Reset from the input stream

This applies what the input stream still holds again. It covers one setup only. All of these must be true:

- **The stream has `limits` retention**, the default. With `interest` or `workqueue`, this reset can delete the only
  copy of your inputs. The script checks this.
- **graph-ingest's consumer is still there and delivers `all`**, the default. With another `deliver_policy` the old
  inputs are skipped. The script checks this; do not change the setting before the restart.
- **The platform ID is still the original one.** Compare the `id` in the first answer with the second part of the entity
  IDs in the second:

  ```bash
  nats kv get semengine_config_<org>_<stem> platform_identity --raw
  nats stream get ENTITY --last-for 'entity.>'
  ```

**For any other setup this page has no tested reset.** Delete nothing and keep the copy, which holds your inputs.

The names in the script are for the default input, the stream `ENTITY` with the subject `entity.>`. For another one,
`nats consumer ls <stream>` shows the consumer, whose name starts with `graph-ingest-`.

```bash
set -euo pipefail
stream=ENTITY
consumer=graph-ingest-entity-wildcard
buckets="GRAPH_INGEST_APPLIED_SEQ RULE_STATE GRAPH_INDEX_RECORDS EMBEDDING_INDEX
  OUTGOING_INDEX INCOMING_INDEX ALIAS_INDEX PREDICATE_INDEX NAME_INDEX"

retention=$(nats stream info "$stream" --json | jq -r .config.retention)
deliver=$(nats consumer info "$stream" "$consumer" --json | jq -r .config.deliver_policy)
if [ "$retention" != limits ] || [ "$deliver" != all ]; then
  echo "retention $retention, deliver $deliver: not covered, nothing deleted"; exit 1
fi

streams=$(nats stream ls --all --names)
nats consumer rm -f "$stream" "$consumer"
for bucket in $buckets; do
  if grep -qx "KV_$bucket" <<<"$streams"; then nats kv rm -f "$bucket"; fi
done

consumers=$(nats consumer ls "$stream" --names)
streams=$(nats stream ls --all --names)
if grep -x "$consumer" <<<"$consumers"; then echo "still there: see above"; exit 1; fi
for bucket in $buckets; do
  if grep -x "KV_$bucket" <<<"$streams"; then echo "still there: see above"; exit 1; fi
done
echo done
```

| | After this reset and a start |
| --- | --- |
| Inputs still in the stream | Applied again, and the indexes match the entities |
| Inputs the stream lost in the cut, or removed by `max_age` or `max_bytes` | Not applied; send them again if you can |
| Changes made by request instead of through the stream | Not brought back if they were lost; make them again |
| Entities deleted by request | Back, if the stream still holds their inputs; delete them again |
| Rules on entities | Each match is evaluated again with cooldowns, counts and limits starting over, so an action can run a second time |

Deleting less is not enough. Without the consumer's removal nothing is applied again, and deleting only
`GRAPH_INDEX_RECORDS` leaves index rows of entities that no longer exist.

## How this was tested

No machine was switched off. The tests recorded which bytes a NATS server had forced to disk, stopped the server and
SemEngine at once, kept only those bytes, and started both again. With `always` on v2.15.4, six of six such cuts under load
came back with every acknowledged input applied and an index equal to a fresh build. Both scripts were run
on a small store whose entities had been put back to an earlier moment.

Not tested: a real power cut, a disk that damages data or reports a sync it did not do, more than one replica, a
compressed or encrypted store, a store of more than a few thousand entities, and rule deadlines, workflow phases and
rules that read messages after a reset.
