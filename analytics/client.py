"""Opt-in transport. No redirects, repository data or account credentials."""
import http.client
import sys
import urllib.parse

url = urllib.parse.urlsplit(sys.argv[1])
conn = http.client.HTTPSConnection(url.hostname, url.port, timeout=3)
conn.request("POST", "/usage", sys.stdin.buffer.read(32),
             {"Content-Type": "text/plain"})
sys.exit(0 if conn.getresponse().status == 204 else 1)
