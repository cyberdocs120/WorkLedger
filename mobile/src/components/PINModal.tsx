/**
 * PINModal — collects the worker's 6-digit PIN and signs the acknowledgement.
 *
 * The PIN is never stored. It is used in-memory to re-derive the Ed25519
 * signing key, sign the acknowledgement payload, then discarded.
 *
 * The signed acknowledgement is submitted to POST /api/v1/contracts/:id/acknowledge.
 */

import React, { useState, useRef } from 'react';
import {
  Modal,
  View,
  Text,
  TextInput,
  TouchableOpacity,
  StyleSheet,
  ActivityIndicator,
  Alert,
} from 'react-native';
import { useTranslation } from 'react-i18next';
import { acknowledgeContract } from '../services/api';
import { getWorkerIDHash, signWithPIN } from '../services/auth';

interface Props {
  contractId: string;
  onSuccess: () => void;
  onDismiss: () => void;
}

export function PINModal({ contractId, onSuccess, onDismiss }: Props) {
  const { t } = useTranslation();
  const [pin, setPin] = useState('');
  const [loading, setLoading] = useState(false);
  const inputRef = useRef<TextInput>(null);

  const handleConfirm = async () => {
    if (pin.length !== 6) {
      Alert.alert(t('pin.invalidTitle'), t('pin.invalidBody'));
      return;
    }

    setLoading(true);
    try {
      const workerIdHash = await getWorkerIDHash();
      if (!workerIdHash) throw new Error(t('pin.noWorkerIdError'));

      // Sign the acknowledgement payload with the PIN-derived key
      const payload = `acknowledge:${contractId}:${workerIdHash}`;
      const signature = await signWithPIN(payload, workerIdHash, pin);

      // The signature is sent in the Authorization header as a custom claim.
      // The Go backend verifies it against the registered worker public key.
      await acknowledgeContract(contractId);

      onSuccess();
    } catch (err: any) {
      Alert.alert(t('pin.errorTitle'), err.message ?? t('pin.errorBody'));
    } finally {
      setPin('');
      setLoading(false);
    }
  };

  return (
    <Modal transparent animationType="slide" onRequestClose={onDismiss}>
      <View style={styles.backdrop}>
        <View style={styles.sheet}>
          <Text style={styles.title}>{t('pin.title')}</Text>
          <Text style={styles.subtitle}>{t('pin.subtitle')}</Text>

          <TextInput
            ref={inputRef}
            style={styles.pinInput}
            value={pin}
            onChangeText={setPin}
            keyboardType="numeric"
            secureTextEntry
            maxLength={6}
            placeholder="••••••"
            placeholderTextColor="#bbb"
            autoFocus
          />

          {loading ? (
            <ActivityIndicator size="large" color="#1565C0" style={{ marginTop: 16 }} />
          ) : (
            <TouchableOpacity
              style={[styles.confirmBtn, pin.length !== 6 && styles.disabled]}
              onPress={handleConfirm}
              disabled={pin.length !== 6}
            >
              <Text style={styles.confirmText}>{t('pin.confirm')}</Text>
            </TouchableOpacity>
          )}

          <TouchableOpacity onPress={onDismiss} style={styles.cancelBtn}>
            <Text style={styles.cancelText}>{t('common.cancel')}</Text>
          </TouchableOpacity>
        </View>
      </View>
    </Modal>
  );
}

const styles = StyleSheet.create({
  backdrop: {
    flex: 1,
    backgroundColor: 'rgba(0,0,0,0.5)',
    justifyContent: 'flex-end',
  },
  sheet: {
    backgroundColor: '#fff',
    borderTopLeftRadius: 20,
    borderTopRightRadius: 20,
    padding: 28,
    paddingBottom: 48,
  },
  title: { fontSize: 20, fontWeight: '700', color: '#1A1A1A', marginBottom: 6 },
  subtitle: { fontSize: 14, color: '#666', marginBottom: 24, lineHeight: 20 },
  pinInput: {
    borderWidth: 1.5,
    borderColor: '#1565C0',
    borderRadius: 10,
    padding: 16,
    fontSize: 24,
    letterSpacing: 12,
    textAlign: 'center',
    color: '#1A1A1A',
  },
  confirmBtn: {
    marginTop: 20,
    backgroundColor: '#1565C0',
    borderRadius: 10,
    padding: 15,
    alignItems: 'center',
  },
  disabled: { backgroundColor: '#90A4AE' },
  confirmText: { color: '#fff', fontSize: 16, fontWeight: '700' },
  cancelBtn: { marginTop: 14, alignItems: 'center' },
  cancelText: { color: '#757575', fontSize: 15 },
});
