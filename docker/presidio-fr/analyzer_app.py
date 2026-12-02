"""Presidio's own server, with the recognizer class of this image known to its registry.

A registry file can only name a recognizer class that is already imported: this module
imports it, then hands over to Presidio's app unchanged.
"""

import onnx_ner_recognizer  # noqa: F401  (registers the class)
import tldextract
from app import create_app  # noqa: F401

# Presidio's email recognizer checks the domain of an address with tldextract, whose first
# call downloads the public suffix list and caches it under a file lock. Where the analyzer
# may reach nothing but the DNS (as the network policies of a cluster want it), that download
# hangs with the lock held: the worker freezes, the health probes fail, Kubernetes kills it,
# and every text column of a scan comes back not analyzed. The list the package ships with
# answers the same for every suffix but the newest few: it is the one used, and nothing is
# downloaded or written.
tldextract.tldextract.TLD_EXTRACTOR = tldextract.TLDExtract(suffix_list_urls=(), cache_dir=None)
