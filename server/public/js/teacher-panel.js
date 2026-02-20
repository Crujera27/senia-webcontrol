class TeacherPanel {
    constructor(classroom, isOnline, profiles, incidents) {
        this.roomNumber = classroom;
        this.isOnline = isOnline;
        this.profiles = profiles;
        this.incidents = incidents || [];
        this.isMuted = false;
        this.ws = null;
        this.alarmAudio = null;
        this.voiceAudio = null;
        this.isInitialLoad = true;
        this.policyChanges = {
            ai: false, // blocked by default
            games: false, // blocked by default
            social: false, // blocked by default
            manual: true, // enabled by default
            anarchy: false // disabled by default
        };

        // Get DOM elements with null checks
        this.openPolicyModalBtn = document.getElementById('openPolicyModal');
        this.policyModal = document.getElementById('policyModal');
        this.closePolicyModalBtn = document.getElementById('closePolicyModal');
        this.applyChangesBtn = document.getElementById('applyPolicyChanges');
        this.cancelChangesBtn = document.getElementById('cancelPolicyChanges');
        this.muteBtn = document.getElementById('muteBtn');
        this.incidentsContainer = document.getElementById('incidentsContainer');

        // Advanced options modal elements
        this.openAdvancedModalBtn = document.getElementById('openAdvancedModal');
        this.advancedModal = document.getElementById('advancedModal');
        this.closeAdvancedModalBtn = document.getElementById('closeAdvancedModal');
        this.closeAdvancedModalFooterBtn = document.getElementById('closeAdvancedModalFooter');
        this.restartBrowsersBtn = document.getElementById('restartBrowsersBtn');

        console.log('TeacherPanel initialized with elements:', {
            modal: !!this.policyModal,
            openBtn: !!this.openPolicyModalBtn,
            closeBtn: !!this.closePolicyModalBtn,
            muteBtn: !!this.muteBtn,
            incidents: !!this.incidentsContainer,
            advancedModal: !!this.advancedModal,
            restartBrowsersBtn: !!this.restartBrowsersBtn
        });

        this.init();
    }

    init() {
        this.setupAudio();
        this.createAckButton();
        this.setupModal();
        this.setupEventListeners();
        this.renderIncidents();
        this.connectWebSocket();
        this.setupSessionCleanup();
    }

    setupSessionCleanup() {
        // Cleanup teacher session when page is unloaded/closed
        window.addEventListener('beforeunload', () => {
            this.endTeacherSession();
        });
        
        // Also cleanup when navigating away
        window.addEventListener('pagehide', () => {
            this.endTeacherSession();
        });
    }

    async endTeacherSession() {
        // Notify server to release this classroom from management
        try {
            await fetch('/api/teacher/end-session', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                    classroom_number: this.roomNumber
                }),
                keepalive: true // Ensure request completes even if page unloads
            });
        } catch (error) {
            console.error('Error ending teacher session:', error);
        }
    }

    setupAudio() {
        this.voiceAudio = new Audio('/static/voiceAlarm.mp3');
        this.voiceAudio.loop = false;
        this.webSocketAudio = new Audio('/static/webSocketAlarm.mp3');
        this.webSocketAudio.loop = false;
    }

    createAckButton() {
        // Remove existing ACK button if present
        const existingBtn = document.getElementById('ack-btn');
        if (existingBtn) {
            existingBtn.remove();
        }

        const ackBtn = document.createElement('button');
        ackBtn.id = 'ack-btn';
        ackBtn.style.cssText = `
            display: none;
            position: fixed;
            top: 20px;
            right: 20px;
            padding: 12px 24px;
            background: #dc2626;
            color: white;
            border: none;
            border-radius: 6px;
            font-size: 1rem;
            font-weight: 600;
            cursor: pointer;
            z-index: 10000;
            box-shadow: 0 4px 12px rgba(220, 38, 38, 0.4);
            animation: pulse 1s infinite;
        `;
        ackBtn.textContent = 'ACK';
        ackBtn.addEventListener('click', () => this.acknowledgeAlert());
        document.body.appendChild(ackBtn);
        this.ackBtnEl = ackBtn;
    }

    acknowledgeAlert() {
        // Stop all audio
        if (this.voiceAudio) {
            this.voiceAudio.pause();
            this.voiceAudio.currentTime = 0;
        }
        if (this.webSocketAudio) {
            this.webSocketAudio.pause();
            this.webSocketAudio.currentTime = 0;
        }
        // Hide ACK button
        if (this.ackBtnEl) {
            this.ackBtnEl.style.display = 'none';
        }
    }

    setupModal() {
        // Initialize policy states (all blocked by default)
        this.currentPolicies = {
            ai: false,        // false = blocked, true = allowed
            games: false,
            social: false,
            streaming: false,
            anarchy: false
        };

        this.updatePolicyButtons();
    }

    setupEventListeners() {
        // Setup search listener
        const searchInput = document.getElementById('searchIncidents');
        if (searchInput) {
            searchInput.addEventListener('input', (e) => this.handleSearch(e));
        }

        // Mute button
        if (this.muteBtn) {
            this.muteBtn.addEventListener('click', () => this.toggleMute());
        }

        // Policy Modal controls
        if (this.openPolicyModalBtn) {
            this.openPolicyModalBtn.addEventListener('click', () => this.openPolicyModal());
        }
        if (this.closePolicyModalBtn) {
            this.closePolicyModalBtn.addEventListener('click', () => this.closePolicyModal());
        }
        if (this.cancelChangesBtn) {
            this.cancelChangesBtn.addEventListener('click', () => this.closePolicyModal());
        }
        if (this.applyChangesBtn) {
            this.applyChangesBtn.addEventListener('click', () => this.applyPolicyChanges());
        }
        if (this.policyModal) {
            // Close modal when clicking background
            const modalBackground = this.policyModal.querySelector('.modal-background');
            if (modalBackground) {
                modalBackground.addEventListener('click', () => this.closePolicyModal());
            }
        }

        // Advanced Options Modal controls
        if (this.openAdvancedModalBtn) {
            this.openAdvancedModalBtn.addEventListener('click', () => this.openAdvancedModal());
        }
        if (this.closeAdvancedModalBtn) {
            this.closeAdvancedModalBtn.addEventListener('click', () => this.closeAdvancedModal());
        }
        if (this.closeAdvancedModalFooterBtn) {
            this.closeAdvancedModalFooterBtn.addEventListener('click', () => this.closeAdvancedModal());
        }
        if (this.advancedModal) {
            // Close modal when clicking background
            const modalBackground = this.advancedModal.querySelector('.modal-background');
            if (modalBackground) {
                modalBackground.addEventListener('click', () => this.closeAdvancedModal());
            }
        }

        // Restart Browsers button
        if (this.restartBrowsersBtn) {
            this.restartBrowsersBtn.addEventListener('click', () => this.handleRestartBrowsers());
        }

        // Setup policy buttons
        this.setupPolicyButtons();
    }

    setupPolicyButtons() {
        // Get all policy button groups
        const buttonGroups = document.querySelectorAll('[data-policy]');

        buttonGroups.forEach(button => {
            button.addEventListener('click', (e) => this.handlePolicyClick(e));
        });

        // Update button appearances
        this.updateAllPolicyButtons();
    }

    handlePolicyClick(e) {
        const button = e.currentTarget;
        const policy = button.dataset.policy;
        const status = button.dataset.status;

        if (!policy) return;

        // Update policy state based on button clicked
        switch (status) {
            case 'allowed':
                this.policyChanges[policy] = true; // allowed = true
                break;
            case 'blocked':
                this.policyChanges[policy] = false; // blocked = false
                break;
            case 'enabled':
                this.policyChanges[policy] = true; // enabled = true
                break;
            case 'disabled':
                this.policyChanges[policy] = false; // disabled = false
                break;
        }

        this.updateAllPolicyButtons();
    }

    updateAllPolicyButtons() {
        const buttonGroups = document.querySelectorAll('[data-policy]');

        buttonGroups.forEach(button => {
            const policy = button.dataset.policy;
            const status = button.dataset.status;
            const currentState = this.policyChanges[policy];

            // Remove all selection classes first
            button.classList.remove('is-selected', 'is-danger', 'is-warning');

            // Apply appropriate styling based on current state
            if (policy === 'anarchy') {
                if ((status === 'enabled' && currentState) || (status === 'disabled' && !currentState)) {
                    button.classList.add('is-selected');
                    if (status === 'enabled') button.classList.add('is-warning');
                }
            } else if (policy === 'manual') {
                if ((status === 'enabled' && currentState) || (status === 'disabled' && !currentState)) {
                    button.classList.add('is-selected');
                    if (status === 'disabled') button.classList.add('is-danger');
                }
                // Disable manual blocks buttons when anarchy is active
                if (this.policyChanges.anarchy) {
                    button.disabled = true;
                    button.classList.add('is-static');
                } else {
                    button.disabled = false;
                    button.classList.remove('is-static');
                }
            } else { // ai, games, social, streaming
                if ((status === 'blocked' && !currentState) || (status === 'allowed' && currentState)) {
                    button.classList.add('is-selected');
                    if (status === 'blocked') button.classList.add('is-danger');
                }
            }
        });
    }



    openPolicyModal() {
        const modal = document.getElementById('policyModal');
        if (modal) {
            modal.classList.add('is-active');
            document.documentElement.classList.add('is-clipped');
        }
    }

    closePolicyModal() {
        const modal = document.getElementById('policyModal');
        if (modal) {
            modal.classList.remove('is-active');
            document.documentElement.classList.remove('is-clipped');
        }
    }

    async resetClassroomPolicies() {
        try {
            const response = await fetch('/api/teacher/reset-policies', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                    classroom_number: this.roomNumber
                })
            });

            if (response.ok) {
                console.log('Classroom policies reset to default');
                this.showNotification('Policies reset to default profile', 'info');
            } else {
                console.error('Failed to reset policies:', response.status);
            }
        } catch (error) {
            console.error('Error resetting policies:', error);
        }
    }

    togglePolicy(policyType) {
        if (policyType === 'anarchy') {
            // Anarchy mode toggles all other policies
            if (this.currentPolicies.anarchy) {
                // Disable anarchy, block everything
                this.currentPolicies = {
                    ai: false,
                    games: false,
                    social: false,
                    streaming: false,
                    anarchy: false
                };
            } else {
                // Enable anarchy, allow everything
                this.currentPolicies = {
                    ai: true,
                    games: true,
                    social: true,
                    streaming: true,
                    anarchy: true
                };
            }
        } else {
            this.currentPolicies[policyType] = !this.currentPolicies[policyType];
            if (this.currentPolicies.anarchy) {
                this.currentPolicies.anarchy = false;
            }
        }

        this.updatePolicyButtons();
    }

    updatePolicyButtons() {
        const policies = ['ai', 'games', 'social', 'streaming', 'anarchy'];

        policies.forEach(policy => {
            const buttonId = `toggle${policy.charAt(0).toUpperCase() + policy.slice(1)}`;
            const button = document.getElementById(buttonId);

            if (!button) {
                console.warn(`Button ${buttonId} not found`);
                return;
            }

            const statusSpan = button.querySelector('.policy-status');

            if (!statusSpan) {
                console.warn(`Status span not found in button ${buttonId}`);
                return;
            }

            if (this.currentPolicies[policy]) {
                button.classList.add('is-allowed');
                statusSpan.textContent = policy === 'anarchy' ? 'Enabled' : 'Allowed';
            } else {
                button.classList.remove('is-allowed');
                statusSpan.textContent = policy === 'anarchy' ? 'Disabled' : 'Blocked';
            }
        });
    }

    async applyPolicyChanges() {
        const applyBtn = document.getElementById('applyPolicyChanges');
        if (applyBtn) {
            applyBtn.classList.add('is-loading');
            applyBtn.disabled = true;
        }

        try {
            const policiesToApply = this.policyChanges || {};

            const response = await fetch('/api/teacher/apply-policies', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({
                    classroom_number: this.roomNumber,
                    policies: policiesToApply
                })
            });

            if (response.ok) {
                this.showNotification('Policies applied successfully!', 'success');
                this.closePolicyModal();
            } else {
                let errorMessage = 'Failed to apply policies';
                try {
                    const text = await response.text();
                    try {
                        const errorData = JSON.parse(text);
                        errorMessage = errorData.error || errorMessage;
                    } catch {
                        errorMessage = text || errorMessage;
                    }
                } catch {
                    // do nothing
                }
                this.showNotification('Error: ' + errorMessage, 'danger');
            }
        } catch (error) {
            this.showNotification('Connection error: ' + error.message, 'danger');
        } finally {
            if (applyBtn) {
                applyBtn.classList.remove('is-loading');
                applyBtn.disabled = false;
            }
        }
    }

    showNotification(message, type = 'info') {
        // Create notification element
        const notification = document.createElement('div');
        notification.className = `notification is-${type} is-light`;
        notification.style.cssText = 'position: fixed; top: 20px; right: 20px; z-index: 10001; max-width: 300px; animation: slideIn 0.3s ease-out;';
        notification.innerHTML = `
            <button class="delete"></button>
            ${message}
        `;

        document.body.appendChild(notification);

        // Auto remove after 5 seconds
        setTimeout(() => {
            if (notification.parentNode) {
                notification.remove();
            }
        }, 5000);

        // Remove on click
        notification.querySelector('.delete').addEventListener('click', () => {
            notification.remove();
        });
    }

    toggleMute() {
        this.isMuted = !this.isMuted;
        if (this.isMuted) {
            this.muteBtn.innerHTML = '<i class="fas fa-volume-up"></i> <span>Unmute</span>';
            this.muteBtn.classList.add('muted');
            // Stop all sounds when muting
            if (this.alarmAudio) {
                this.alarmAudio.pause();
                this.alarmAudio.currentTime = 0;
            }
            if (this.voiceAudio) {
                this.voiceAudio.pause();
                this.voiceAudio.currentTime = 0;
            }
        } else {
            this.muteBtn.innerHTML = '<i class="fas fa-volume-mute"></i> <span>Mute</span>';
            this.muteBtn.classList.remove('muted');
        }
    }

    handleSearch(e) {
        this.searchQuery = e.target.value.toLowerCase().trim();
        this.renderIncidents();
    }

    playAlert() {
        if (this.isMuted) return;

        // Show ACK button
        if (this.ackBtnEl) {
            this.ackBtnEl.style.display = 'block';
        }

        // Play voice alarm
        if (this.voiceAudio) {
            this.voiceAudio.currentTime = 0;
            this.voiceAudio.play().catch(() => {
                // Fallback to websocket alarm if voice fails
                if (this.webSocketAudio) {
                    this.webSocketAudio.currentTime = 0;
                    this.webSocketAudio.play().catch(() => { });
                }
            });
        }
    }

    renderIncidents() {
        if (!this.incidents || this.incidents.length === 0) {
            this.incidentsContainer.innerHTML =
                '<div class="notification is-light has-text-centered">' +
                '<i class="fas fa-hourglass-end has-text-grey mb-2" style="font-size: 2rem;"></i>' +
                '<p class="has-text-grey">No incidents yet</p>' +
                '</div>';
            return;
        }

        // Sort incidents by timestamp (newest first)
        const sorted = [...this.incidents].sort((a, b) => {
            const timeA = new Date(a.timestamp || a.time || 0).getTime();
            const timeB = new Date(b.timestamp || b.time || 0).getTime();
            return timeB - timeA; // Newest first
        });

        // Filter by system hostname if search query is present
        let filtered = sorted;
        if (this.searchQuery) {
            filtered = sorted.filter(inc => {
                const hostname = (inc.hostname || '').toLowerCase();
                return hostname.includes(this.searchQuery);
            });
        }

        if (filtered.length === 0) {
            this.incidentsContainer.innerHTML =
                '<div class="no-incidents">' +
                '<i class="fas fa-search"></i>' +
                '<div>No incidents match your search</div>' +
                '</div>';
            return;
        }

        // Sort incidents by timestamp (newest first)
        filtered.sort((a, b) => {
            // Use blocked_at timestamp first, then created_at as fallback
            const timeA = a.blocked_at ? new Date(a.blocked_at) : (a.created_at ? new Date(a.created_at) : new Date(0));
            const timeB = b.blocked_at ? new Date(b.blocked_at) : (b.created_at ? new Date(b.created_at) : new Date(0));
            return timeB - timeA; // Newest first
        });

        let html = '';
        for (let inc of filtered.slice(0, 50)) {
            const formattedTime = this.formatTime(inc.timestamp || inc.blocked_at || inc.created_at) || 'Just now';
            html += '<div class="box py-3 px-4 mb-2">' +
                '<div class="columns is-mobile is-vcentered mb-0">' +
                '<div class="column">' +
                '<p class="has-text-danger has-text-weight-semibold mb-1">' +
                '<i class="fas fa-ban mr-2"></i>' + this.escapeHTML(inc.domain || inc.url || 'Unknown Site') + '</p>' +
                '<div class="is-flex is-align-items-center is-flex-wrap-wrap" style="gap: 1rem;">' +
                '<span class="is-size-7 has-text-grey">' +
                '<i class="fas fa-laptop mr-1"></i>' + this.escapeHTML(inc.hostname || inc.client_ip || 'Unknown Device') + '</span>' +
                (inc.users ? '<span class="is-size-7 has-text-info">' +
                    '<i class="fas fa-users mr-1"></i>' + this.escapeHTML(inc.users) + '</span>' : '') +
                '</div>' +
                '</div>' +
                '<div class="column is-narrow">' +
                '<span class="tag is-light">' +
                '<i class="fas fa-clock mr-1"></i>' + formattedTime + '</span>' +
                '</div>' +
                '</div>' +
                '</div>';
        }
        this.incidentsContainer.innerHTML = html;
    }

    escapeHTML(text) {
        const div = document.createElement('div');
        div.textContent = text;
        return div.innerHTML;
    }

    formatTime(timestamp) {
        if (!timestamp) return null;
        try {
            const date = new Date(timestamp);
            // Use user's locale with consistent 24-hour format
            const options = {
                hour12: false,
                hour: '2-digit',
                minute: '2-digit',
                second: '2-digit',
                timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone
            };
            return date.toLocaleTimeString(navigator.languages || [navigator.language || 'en-US'], options);
        } catch (e) {
            return null;
        }
    }

    connectWebSocket() {
        // Close existing connection if any
        if (this.ws) {
            this.ws.close();
            this.ws = null;
        }

        const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
        const wsURL = `${protocol}//${window.location.host}/ws/teacher-incidents?classroom=${this.roomNumber}`;

        try {
            this.ws = new WebSocket(wsURL);

            this.ws.addEventListener('open', () => {
                console.log('WebSocket connected for classroom ' + this.roomNumber);
                // Update status indicator to connected
                const statusEl = document.getElementById('statusIndicator');
                if (statusEl) {
                    statusEl.innerHTML = '<i class="fas fa-circle mr-2" style="font-size: 0.7rem; color: #10b981;"></i> Connected';
                    statusEl.className = 'tag is-success';
                }
                // Enable the Policy Settings button
                if (this.openPolicyModalBtn) {
                    this.openPolicyModalBtn.disabled = false;
                }
            });

            this.ws.addEventListener('message', (event) => {
                try {
                    const incident = JSON.parse(event.data);
                    if (incident && incident.hostname) {
                        console.log('Received live incident via WebSocket:', incident);

                        // This is always a live incident, add to array and play alert
                        this.playAlert();
                        this.incidents.unshift(incident);
                        this.renderIncidents();
                    }
                } catch (error) {
                    console.error('Failed to parse WebSocket message:', error, 'Data:', event.data);
                }
            });

            // Initial load flag is now handled per-message via the 'initial' field

            this.ws.addEventListener('error', (error) => {
                console.error('WebSocket error:', error);
                // Update status indicator to show error
                const statusEl = document.getElementById('statusIndicator');
                if (statusEl) {
                    statusEl.innerHTML = '<i class="fas fa-circle mr-2" style="font-size: 0.7rem; color: #ef4444;"></i> Disconnected';
                    statusEl.className = 'tag is-danger';
                }
            });

            this.ws.addEventListener('close', () => {
                console.log('WebSocket closed. Attempting to reconnect in 5 seconds...');
                // Update status indicator to show disconnected
                const statusEl = document.getElementById('statusIndicator');
                if (statusEl) {
                    statusEl.innerHTML = '<i class="fas fa-circle mr-2" style="font-size: 0.7rem; color: #f59e0b;"></i> Reconnecting...';
                    statusEl.className = 'tag is-warning';
                }

                setTimeout(() => {
                    this.connectWebSocket();
                }, 5000);
            });
        } catch (error) {
            console.error('Failed to create WebSocket:', error);
        }
    }

    // Advanced Options Modal methods
    openAdvancedModal() {
        if (this.advancedModal) {
            this.advancedModal.classList.add('is-active');
        }
    }

    closeAdvancedModal() {
        if (this.advancedModal) {
            this.advancedModal.classList.remove('is-active');
        }
    }

    // Restart Browsers handler
    async handleRestartBrowsers() {
        if (!this.restartBrowsersBtn) {
            console.error('Restart browsers button not found');
            return;
        }

        // Disable button and add loading state
        const originalText = this.restartBrowsersBtn.innerHTML;
        this.restartBrowsersBtn.disabled = true;
        this.restartBrowsersBtn.innerHTML = '<span class="icon"><i class="fas fa-spinner fa-spin"></i></span><span>Restarting...</span>';

        try {
            const response = await fetch('/api/student/restart-browsers', {
                method: 'POST',
                headers: {
                    'Content-Type': 'application/json'
                },
                body: JSON.stringify({
                    classroom_number: this.roomNumber
                })
            });

            console.log('Restart browsers response status:', response.status);

            if (!response.ok) {
                let errorMessage = `HTTP ${response.status}`;
                try {
                    const errorText = await response.text();
                    console.log('Error response text:', errorText);
                    // Try to parse as JSON
                    try {
                        const errorData = JSON.parse(errorText);
                        errorMessage = errorData.message || errorText;
                    } catch {
                        // If not JSON, use the text as-is
                        errorMessage = errorText || errorMessage;
                    }
                } catch {
                    // If reading response fails, use status code
                }
                throw new Error(errorMessage);
            }

            const data = await response.json();
            console.log('Browser restart initiated:', data);

            // Show success notification
            this.showNotification('Browser Restart', 'Student browsers are being restarted gracefully.', 'is-success');

            // Close the modal
            this.closeAdvancedModal();
        } catch (error) {
            console.error('Failed to restart browsers:', error);
            this.showNotification('Browser Restart Failed', error.message || 'Unknown error', 'is-danger');
        } finally {
            // Re-enable button and restore original text
            this.restartBrowsersBtn.disabled = false;
            this.restartBrowsersBtn.innerHTML = originalText;
        }
    }

    // Show notification helper
    showNotification(title, message, type = 'is-info') {
        // Create a simple notification
        console.log(`[${type}] ${title}: ${message}`);
        
        // Create and show a temporary toast notification
        const notification = document.createElement('div');
        notification.className = `notification ${type}`;
        notification.style.position = 'fixed';
        notification.style.top = '20px';
        notification.style.right = '20px';
        notification.style.zIndex = '9999';
        notification.style.minWidth = '300px';
        
        notification.innerHTML = `
            <button class="delete"></button>
            <strong>${title}</strong><br>
            ${message}
        `;
        
        document.body.appendChild(notification);
        
        // Add close button handler
        const deleteBtn = notification.querySelector('.delete');
        if (deleteBtn) {
            deleteBtn.addEventListener('click', () => notification.remove());
        }
        
        // Auto-remove after 5 seconds
        setTimeout(() => {
            if (notification.parentNode) {
                notification.remove();
            }
        }, 5000);
    }
}
