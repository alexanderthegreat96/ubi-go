"""
UbiGo Python Client
-------------------
A comprehensive, type-annotated, and robust Python client for the Ubi-Go API backend.
Handles authentication, stats, profiles, and error management.
"""

import time
from datetime import datetime, timezone
from email.utils import parsedate_to_datetime

import requests
from typing import Any, Dict, List, Optional, Union

class UbiGoClientError(Exception):
    """Base exception for UbiGoClient errors."""
    pass

class UbiGoAPIError(UbiGoClientError):
    """Raised when the API returns an error response."""
    def __init__(self, status_code: int, message: str, response: Optional[requests.Response] = None):
        self.status_code = status_code
        self.message = message
        self.response = response
        #: Seconds the server asked to wait before trying again, or None.
        self.retry_after = _retry_after(response)
        super().__init__(f"API Error {status_code}: {message}")

class ResultMeta:
    """
    Describes how a result was obtained:
        stale: True if the data is outdated and served because Ubisoft is unavailable.
        cached_at: When cached data was fetched from Ubisoft (RFC 3339), else None.
        missing: get_stats only, the uids that could not be fetched because of an outage.
            Stale items in a get_stats result carry their own "stale" and "cachedAt".
    """
    stale: bool = False
    cached_at: Optional[str] = None
    missing: List[str] = []

    def _set_meta(self, envelope: Dict[str, Any]) -> None:
        self.stale = bool(envelope.get("stale", False))
        self.cached_at = envelope.get("cachedAt")
        self.missing = envelope.get("missing") or []

class ResultDict(ResultMeta, dict):
    """A plain dict with the ResultMeta attributes."""

class ResultList(ResultMeta, list):
    """A plain list with the ResultMeta attributes."""

def _retry_after(resp: Optional[requests.Response]) -> Optional[float]:
    # "is None", because a Response with an error status is falsy.
    value = None if resp is None else resp.headers.get("Retry-After")
    if not value:
        return None
    try:
        return max(float(int(value)), 0.0)
    except ValueError:
        pass
    try:
        date = parsedate_to_datetime(value)
    except (TypeError, ValueError):
        return None
    if date.tzinfo is None:
        date = date.replace(tzinfo=timezone.utc)
    return max((date - datetime.now(timezone.utc)).total_seconds(), 0.0)

class UbiGoClient:
    """
    Python client for the Ubi-Go API backend.
    """
    CONNECT_TIMEOUT = 5

    def __init__(self, base_url: str, timeout: float = 60, api_key: Optional[str] = None,
                 max_retries: int = 2, max_retry_wait: float = 30):
        """
        Args:
            base_url: The root URL of the Ubi-Go API (e.g., http://localhost:8080)
            timeout: Seconds to wait for a response. The server retries Ubisoft by itself, so
                a lower value can give up on a request that would have worked. Lists of
                hundreds of uids may need more; the server stops after about 3 minutes.
            api_key: Sent in the X-Api-Key header. Not needed if the server runs in dev mode.
            max_retries: How often a GET is repeated after a 503 with a Retry-After header.
                0 turns this off. Reports are never repeated.
            max_retry_wait: Seconds a call may spend waiting for retries in total. If the
                server asks for more, the error is raised right away.
        """
        self.base_url = base_url.rstrip("/")
        self.timeout = timeout
        self.max_retries = max_retries
        self.max_retry_wait = max_retry_wait
        self.session = requests.Session()
        if api_key:
            self.session.headers["X-Api-Key"] = api_key

    def _request_timeout(self) -> Any:
        # An unreachable server should not take the whole timeout to notice.
        if isinstance(self.timeout, (int, float)):
            return (min(self.timeout, self.CONNECT_TIMEOUT), self.timeout)
        return self.timeout

    def _get(self, path: str, params: Optional[Dict[str, Any]] = None, retry: bool = True) -> requests.Response:
        budget = self.max_retry_wait
        retries = self.max_retries if retry else 0
        while True:
            resp = self.session.get(f"{self.base_url}{path}", params=params, timeout=self._request_timeout())
            wait = _retry_after(resp)
            if resp.status_code != 503 or retries <= 0 or wait is None or wait > budget:
                return resp
            resp.close()
            time.sleep(wait)
            budget -= wait
            retries -= 1

    def _handle_response(self, resp: requests.Response) -> Any:
        try:
            data = resp.json()
        except Exception as e:
            raise UbiGoAPIError(resp.status_code, f"Invalid JSON response: {e}", resp)
        if not data.get("success", False):
            raise UbiGoAPIError(resp.status_code, data.get("error", "Unknown error"), resp)
        payload = data.get("data")
        result: Any
        if isinstance(payload, dict):
            result = ResultDict(payload)
        elif isinstance(payload, list):
            result = ResultList(payload)
        else:
            return payload
        result._set_meta(data)
        return result

    def health(self) -> bool:
        """Check if the API is healthy."""
        resp = self._get("/health", retry=False)
        return resp.status_code == 200 and resp.json().get("success", False)

    def ready(self) -> Dict[str, Any]:
        """
        Check the server's Ubisoft session: sessionValid, expiresAt, lastError, nextAttempt.
        Without a session (sessionValid is False) the server still serves cached data.
        """
        resp = self._get("/ready", retry=False)
        if resp.status_code == 503:
            try:
                data = resp.json().get("data")
            except Exception:
                data = None
            # A 503 without it comes from something in front of the server.
            if isinstance(data, dict) and "sessionValid" in data:
                return data
        return self._handle_response(resp)

    def get_profile(self, uid: Optional[str] = None, username: Optional[str] = None, platform: Optional[str] = None) -> Dict[str, Any]:
        """
        Retrieve a user profile by UID or username+platform.
        Raises UbiGoAPIError on error.
        """
        params = {}
        if uid:
            params["uid"] = uid
        if username:
            params["username"] = username
        if platform:
            params["platform"] = platform
        resp = self._get("/profile", params)
        return self._handle_response(resp)

    def get_stats(self, game_id: str, platform: str, uids: Union[str, List[str]]) -> List[Dict[str, Any]]:
        """
        Retrieve stats for one or more player IDs.
        Args:
            game_id: The game/space ID.
            platform: Platform type (e.g., 'uplay', 'xbl', 'psn').
            uids: A single UID or a list of UIDs.
        Returns:
            List of stats dicts. Uids that could not be fetched because of an
            outage are listed in its "missing" attribute.
        Raises UbiGoAPIError on error.
        """
        if isinstance(uids, list):
            uids_param = ",".join(uids)
        else:
            uids_param = uids
        params = {"gameId": game_id, "platform": platform, "uids": uids_param}
        resp = self._get("/stats", params)
        return self._handle_response(resp)

    def get_statscard(self, uid: str, space_id: str) -> Dict[str, Any]:
        """
        Retrieve statscard for a given UID and spaceId.
        Raises UbiGoAPIError on error.
        """
        params = {"uid": uid, "spaceId": space_id}
        resp = self._get("/statscard", params)
        return self._handle_response(resp)

    def check_username(self, username: str, platform: str) -> bool:
        """
        Check if a username is available (if implemented on backend).
        Returns True if available, False if taken or not implemented.
        """
        params = {"username": username, "platform": platform}
        resp = self._get("/username/check", params)
        if resp.status_code == 501:
            return False
        try:
            data = resp.json()
            return data.get("success", False) and data.get("data", False)
        except Exception:
            return False

    def get_games(self) -> List[str]:
        """
        Retrieve the list of supported games.
        Raises UbiGoAPIError on error.
        """
        resp = self._get("/games")
        return self._handle_response(resp)

    def root_api_info(self) -> Dict[str, Any]:
        """
        Get the root API index (endpoints and docs).
        """
        resp = self._get("/")
        try:
            return resp.json()
        except Exception as e:
            raise UbiGoAPIError(resp.status_code, f"Invalid JSON response: {e}", resp)

    def send_report(self, payload: Dict[str, Any]) -> Dict[str, Any]:
        """
        Submit a Ubisoft player report through the /report endpoint.

        The payload mirrors the microservice's ReportPayload contract:
            - platform: one of 'uplay', 'psn', 'xbl'
            - productInstallmentId: the Ubisoft game id (caller-provided)
            - reportedId: the Ubisoft profile id of the reported player
            - reportedUsername: the reported player's username
            - description: the human readable report body
            - reportedVideoLink: comma-separated evidence URLs

        Returns the parsed Ubisoft response (e.g. {"caseId": ..., "caseNumber": ...}).
        Raises:
            ValueError: If payload is not provided.
            UbiGoAPIError: If the API returns an error response.
        """
        if not payload:
            raise ValueError("Payload was never provided")
        url = f"{self.base_url}/report"
        resp = self.session.post(url, json=payload, timeout=self._request_timeout())
        return self._handle_response(resp)

    # Backwards-compatible alias for the original method name.
    report = send_report

    def close(self) -> None:
        """Close the underlying HTTP session."""
        self.session.close()
