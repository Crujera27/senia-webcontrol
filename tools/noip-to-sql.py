#!/usr/bin/env python3
"""
Converts NOIP format blocklists to SQL INSERT statements.

Usage:
    python3 noip-to-sql.py <input_file> <category> [--output OUTPUT_FILE]

Example:
    python3 noip-to-sql.py input.txt social
    python3 noip-to-sql.py input.txt social --output input.sql
"""

import sys
import argparse


def noip_to_sql(input_file, category, output_file=None):
    """Convert NOIP format blocklist to SQL."""
    domains = []
    
    with open(input_file, 'r') as f:
        for line in f:
            line = line.strip()
            if not line or line.startswith('#'):
                continue
            domains.append(line)
    
    if not domains:
        print("No domains found in blocklist", file=sys.stderr)
        return
    
    sql_lines = []
    sql_lines.append(f"-- NOIP Blocklist to SQL: {len(domains)} domains ({category})\n")
    
    batch_size = 50
    for i in range(0, len(domains), batch_size):
        batch = domains[i:i + batch_size]
        sql_lines.append("INSERT IGNORE INTO `hostnames` (`hostname`, `is_blocked`, `category`, `visits`) VALUES")
        
        values = []
        for domain in batch:
            domain = domain.replace("'", "''")  # Escape quotes
            values.append(f"('{domain}', TRUE, '{category}', 0)")
        
        sql_lines.append(",\n".join(values) + ";")
        sql_lines.append("")
    
    sql = "\n".join(sql_lines)
    
    if output_file:
        with open(output_file, 'w') as f:
            f.write(sql)
        print(f"SQL written to {output_file} ({len(domains)} domains)", file=sys.stderr)
    else:
        print(sql)


def main():
    parser = argparse.ArgumentParser(
        description='Convert NOIP format blocklists to SQL',
        epilog="Example: python3 noip-to-sql.py whatsapp.txt social"
    )
    parser.add_argument('input', help='Input blocklist file')
    parser.add_argument('category', help='Category (social, ai, games, streaming, etc)')
    parser.add_argument('--output', '-o', help='Output file (default: stdout)')
    
    args = parser.parse_args()
    
    try:
        noip_to_sql(args.input, args.category, args.output)
    except FileNotFoundError:
        print(f"Error: File not found: {args.input}", file=sys.stderr)
        sys.exit(1)
    except Exception as e:
        print(f"Error: {e}", file=sys.stderr)
        sys.exit(1)


if __name__ == '__main__':
    main()
