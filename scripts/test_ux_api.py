"""Publication regression checks against an explicitly selected local test app.

SHARE_UX_TEST_URL=http://localhost:18001 python3 scripts/test_ux_api.py
Creates synthetic bills only. Never point this at a real user's environment.
"""
import http.cookiejar
import json
import os
import unittest
import urllib.error
import urllib.parse
import urllib.request

BASE = os.environ.get("SHARE_UX_TEST_URL", "").rstrip("/")


class Client:
    def __init__(self):
        self.opener = urllib.request.build_opener(
            urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar())
        )

    def request(self, method, path, body=None, expected=200, public=False):
        data = None if method == "GET" else json.dumps(body or {}).encode()
        request = urllib.request.Request(BASE + "/api" + path, data=data, method=method,
            headers={"Content-Type": "application/json", "X-Requested-With": "XMLHttpRequest", "Origin": BASE})
        try:
            response = (urllib.request.urlopen if public else self.opener.open)(request)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            raw = response.read()
            assert response.status == expected, (method, path, response.status, raw)
            if public:
                assert response.headers.get("Set-Cookie") is None
            return json.loads(raw) if raw else None


@unittest.skipUnless(BASE, "set SHARE_UX_TEST_URL to the isolated local test app")
class PublicationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        parsed = urllib.parse.urlsplit(BASE)
        if parsed.scheme != "http" or parsed.hostname not in {"localhost", "127.0.0.1", "::1"}:
            raise RuntimeError("These mutating tests require an explicitly selected local HTTP app")

    def setUp(self):
        self.client = Client()
        self.bill = self.client.request("POST", "/sessions", expected=201)["id"]
        self.path = f"/sessions/{self.bill}"
        self.client.request("PATCH", self.path, {"title": "UX regression — synthetic"})

    def person(self):
        return self.client.request("POST", self.path + "/people", {"name": "Synthetic Alex"}, expected=201)["id"]

    def dish(self, price=100):
        return self.client.request("POST", self.path + "/dishes", {"name": "Synthetic item", "unitPriceCents": price})["id"]

    def assign(self, dish, person, shares=1):
        self.client.request("PUT", "/portions", {"dishId": dish, "personId": person, "shares": shares})

    def test_publication_requires_items_people_total_and_assignments(self):
        self.client.request("POST", self.path + "/share", expected=409)
        person = self.person()
        dish = self.dish()
        self.assign(dish, person)
        self.client.request("POST", self.path + "/share", expected=409)  # no total
        self.client.request("PATCH", self.path, {"totalPaidCents": 100})
        share = self.client.request("POST", self.path + "/share")
        public = self.client.request("GET", "/view/" + share["viewToken"], public=True)
        self.assertEqual(public["result"]["people"][0]["owedCents"], 100)
        self.assertNotIn("sessionId", public)
        self.assertNotIn("ownerUserId", public)

    def test_unassigned_free_item_is_still_incomplete(self):
        person, dish = self.person(), self.dish()
        self.assign(dish, person)
        self.client.request("PATCH", self.path, {"totalPaidCents": 100})
        self.dish(0)
        self.client.request("POST", self.path + "/share", expected=409)
        self.client.request("POST", self.path + "/share/rotate", expected=409)

    def test_live_link_reports_partial_state_and_can_be_revoked_while_incomplete(self):
        person, dish = self.person(), self.dish()
        self.assign(dish, person)
        self.client.request("PATCH", self.path, {"totalPaidCents": 100})
        share = self.client.request("POST", self.path + "/share")
        public_path = "/view/" + share["viewToken"]
        self.assign(dish, person, 0)
        self.client.request("POST", self.path + "/share", expected=409)
        self.client.request("POST", self.path + "/share/rotate", expected=409)
        public = self.client.request("GET", public_path, public=True)
        self.assertEqual(public["result"]["unassignedDishIds"], [dish])
        self.assertEqual(public["result"]["people"][0]["owedCents"], 0)
        Client().request("DELETE", self.path + "/share", expected=404)
        self.client.request("DELETE", self.path + "/share", expected=204)
        self.client.request("GET", public_path, public=True, expected=404)
        self.assertEqual(self.client.request("GET", self.path)["session"]["shareLinkExists"], False)

    def test_complete_rotation_invalidates_the_old_url(self):
        person, dish = self.person(), self.dish()
        self.assign(dish, person)
        self.client.request("PATCH", self.path, {"totalPaidCents": 100})
        old = self.client.request("POST", self.path + "/share")
        new = self.client.request("POST", self.path + "/share/rotate")
        self.assertNotEqual(old["viewToken"], new["viewToken"])
        self.client.request("GET", "/view/" + old["viewToken"], public=True, expected=404)
        self.client.request("GET", "/view/" + new["viewToken"], public=True)

    def test_explicit_zero_total_for_a_fully_assigned_free_bill(self):
        person, dish = self.person(), self.dish(0)
        self.assign(dish, person)
        self.client.request("PATCH", self.path, {"totalPaidCents": 0})
        share = self.client.request("POST", self.path + "/share")
        public = self.client.request("GET", "/view/" + share["viewToken"], public=True)
        self.assertEqual(public["result"]["people"][0]["owedCents"], 0)


if __name__ == "__main__":
    unittest.main(verbosity=2)
