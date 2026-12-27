"""The "page" plugin: main text and pictures of an ordinary web page.

Reads a KeepIt plugin request (JSON) on standard input. The server has already
fetched the page, so this program never uses the network.
"""

import json
import re
import sys
from urllib.parse import urljoin

import lxml.html
import trafilatura

MAX_IMAGES = 30
SHORT = 200
IMAGE = re.compile(r"!\[[^\]]*\]\(\s*([^)\s]+)[^)]*\)")


def meta(tree, *names):
    for name in names:
        for value in tree.xpath("//meta[@property=$n or @name=$n]/@content", n=name):
            if value.strip():
                return value.strip()
    return ""


def web_address(base, link):
    try:
        address = urljoin(base, link.strip())
    except ValueError:
        return ""
    return address if address.startswith(("http://", "https://")) else ""


def read(request):
    with open(request["htmlFile"], "rb") as file:
        raw = file.read()
    if not raw.strip():
        return {"error": "The page is empty.", "permanent": False}
    url = request["url"]
    tree = lxml.html.fromstring(raw)
    text = trafilatura.extract(
        raw, url=url, output_format="markdown", include_images=True,
        include_links=True, include_formatting=True, include_comments=False,
    ) or ""

    images = [meta(tree, "og:image", "twitter:image")] + IMAGE.findall(text)
    seen = []
    for link in images:
        address = web_address(url, link) if link else ""
        if address and address not in seen and not address.split("?")[0].endswith(".svg"):
            seen.append(address)

    title = meta(tree, "og:title", "twitter:title") or (tree.findtext(".//title") or "").strip()
    embedded = tree.xpath(
        "//video | //iframe[contains(@src,'youtube.com/embed') or contains(@src,'player.vimeo.com')]"
    )
    has_video = bool(embedded or meta(tree, "og:video", "og:video:url") or meta(tree, "og:type").startswith("video"))

    result = {
        "title": title,
        "text": text or meta(tree, "og:description", "description"),
        "media": [{"type": "image", "url": address} for address in seen[:MAX_IMAGES]],
        "hasVideo": has_video,
    }
    # A page that is empty without scripts shows its content only in a browser.
    script_only = len(text) < SHORT and re.search(
        rb"(enable|requires?|need) javascript|javascript (is )?(required|disabled)|<div id=\"(root|__next|app)\"></div>",
        raw, re.IGNORECASE,
    )
    if script_only and not request.get("fromBrowser"):
        result["needsBrowser"] = True
    return result


if __name__ == "__main__":
    json.dump(read(json.load(sys.stdin)), sys.stdout)
