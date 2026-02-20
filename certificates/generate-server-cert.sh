#!/bin/sh
set -e

echo "=== Generating Web Control Server Certificate ==="

echo "Enter certificate details for the Server Certificate:"
read -p "Country Code (C) [ES]: " SERVER_C
SERVER_C=${SERVER_C:-"ES"}
read -p "Organization (O) [IES La Senia]: " SERVER_O
SERVER_O=${SERVER_O:-"IES La Senia"}
read -p "Common Name (CN) [IES La Senia Web Control]: " SERVER_CN
SERVER_CN=${SERVER_CN:-"IES La Senia Web Control"}

if [ ! -f "swc-root-ca.key" ] || [ ! -f "swc-root-ca.crt" ]; then
    echo "ERROR: Root CA not found. Generate it first with ./generate-ca.sh"
    exit 1
fi

if [ -f "runner-server.key" ] || [ -f "runner-server.crt" ]; then
    echo "Server certificate files already exist. Removing them to regenerate."
    rm -f runner-server.key runner-server.crt runner-server.csr
fi

echo "Generating 4096-bit RSA private key for server..."
openssl genrsa -out runner-server.key 4096

echo "Creating certificate signing request..."
openssl req -new -key runner-server.key -out runner-server.csr \
  -subj "/C=$SERVER_C/O=$SERVER_O/CN=$SERVER_CN"

# Create certificate with SAN extensions
echo "Creating server certificate with Subject Alternative Names..."
cat > cert.conf << EOF
[req]
distinguished_name = req_distinguished_name
req_extensions = v3_req
prompt = no

[req_distinguished_name]
C = $SERVER_C
O = $SERVER_O
CN = $SERVER_CN

[v3_req]
keyUsage = digitalSignature, keyEncipherment
extendedKeyUsage = serverAuth
subjectAltName = @alt_names

[alt_names]
DNS.1 = chat.openai.com
DNS.2 = *.openai.com
DNS.3 = chatgpt.com
DNS.4 = *.chatgpt.com
DNS.5 = claude.ai
DNS.6 = *.anthropic.com
DNS.7 = gemini.google.com
DNS.8 = bard.google.com
IP.1 = 127.5.5.5
EOF

echo "Signing certificate with root CA..."
openssl x509 -req -in runner-server.csr -CA swc-root-ca.crt -CAkey swc-root-ca.key \
  -CAcreateserial -out runner-server.crt -days 365 -sha256 -extfile cert.conf -extensions v3_req

chmod 600 runner-server.key
chmod 644 runner-server.crt

rm runner-server.csr cert.conf swc-root-ca.srl 2>/dev/null || true

echo "=== Server Certificate Generated Successfully ==="
echo "Private key: runner-server.key (deploy to main server only)"
echo "Certificate: runner-server.crt (deploy to main server only)"
echo "Root CA:    swc-root-ca.crt (distribute to all clients)"
echo ""
echo "Next steps:"
echo "1. Deploy runner-server.crt and runner-server.key to /etc/senia-runner/certs/ on main server"
echo "2. Distribute swc-root-ca.crt to all client machines"
echo "3. Install swc-root-ca.crt in system trust store on clients"