#!/bin/bash
# domains.txt — список доменов (по одному на строку)

>ips.txt
while read domain; do
    getent hosts "$domain" 2>/dev/null | awk '{print $1}' | grep -E '^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$'
done <domains.txt | sort -u >unique_ips.txt

echo "Собрано $(wc -l <unique_ips.txt) уникальных IP"
