#!/bin/sh
set -e

echo "=== Generating Root CA ==="

echo "Enter certificate details for the Root CA:"
read -p "Country Code (C) [ES]: " CA_C
CA_C=${CA_C:-"ES"}
read -p "Organization (O) [IES La Senia]: " CA_O
CA_O=${CA_O:-"IES La Senia"}
read -p "Common Name (CN) [IES La Senia Root CA]: " CA_CN
CA_CN=${CA_CN:-"IES La Senia Root CA"}

if [ -f "swc-root-ca.key" ] || [ -f "swc-root-ca.crt" ]; then
    echo "Root CA files already exist. Removing them to regenerate."
    rm -f swc-root-ca.key swc-root-ca.crt
fi

echo "Generating 4096-bit RSA private key..."
openssl genrsa -out swc-root-ca.key 4096

echo "Creating self-signed root CA certificate..."
openssl req -new -x509 -days 7300 -key swc-root-ca.key -sha256 -out swc-root-ca.crt \
  -subj "/C=$CA_C/O=$CA_O/CN=$CA_CN"

chmod 600 swc-root-ca.key
chmod 644 swc-root-ca.crt

echo "=== Root CA Generated Successfully ==="
echo "Private key: swc-root-ca.key (KEEP SECURE - NEVER COMMIT)"
echo "Certificate: swc-root-ca.crt (distribute to clients)"
echo ""
echo "WARNING: Keep the private key (swc-root-ca.key) secure!"
echo "It should never be committed to version control or distributed."
echo "Store it offline in a secure location."