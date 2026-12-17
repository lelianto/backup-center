"""Forwards an EventBridge Scheduler invocation to a DBRaft worker.

Environment:
  DBRAFT_WORKER_URL   HTTPS URL of the worker's delivery endpoint ending in /backup
  DBRAFT_WORKER_TOKEN worker bearer token (at least 32 characters)

The input includes the schedule ARN and scheduled time. Together they identify
one scheduled occurrence across retry attempts.
"""

import hashlib
import json
import os
import urllib.error
import urllib.request


def handler(event, context):
    url = os.environ["DBRAFT_WORKER_URL"].strip()
    if not url.startswith("https://"):
        raise ValueError("DBRAFT_WORKER_URL must use https://")
    token = os.environ["DBRAFT_WORKER_TOKEN"]
    if not isinstance(event, dict):
        raise ValueError("scheduler event must be a JSON object")
    schedule_arn = event.get("schedule_arn")
    scheduled_time = event.get("scheduled_time")
    if not isinstance(schedule_arn, str) or not schedule_arn.startswith("arn:"):
        raise ValueError("scheduler event requires a schedule ARN")
    if not isinstance(scheduled_time, str) or not scheduled_time.strip() or scheduled_time.startswith("<"):
        raise ValueError("scheduler event requires a scheduled time")
    occurrence = json.dumps([schedule_arn, scheduled_time], separators=(",", ":"))
    delivery = hashlib.sha256(occurrence.encode("utf-8")).hexdigest()

    request = urllib.request.Request(
        url,
        data=b"",
        method="POST",
        headers={
            "Authorization": "Bearer " + token,
            "X-SendMQ-Delivery-Id": delivery,
        },
    )
    try:
        with urllib.request.urlopen(request, timeout=15) as response:
            body = response.read(4096).decode("utf-8", "replace")
            status = response.status
    except urllib.error.HTTPError as error:
        body = error.read(1024).decode("utf-8", "replace")
        raise RuntimeError(f"worker returned HTTP {error.code}: {body}") from error

    if status not in (200, 202):
        raise RuntimeError(f"worker returned unexpected HTTP {status}")
    try:
        record = json.loads(body)
    except json.JSONDecodeError:
        record = {}
    return {"status": status, "execution": record.get("ID")}
