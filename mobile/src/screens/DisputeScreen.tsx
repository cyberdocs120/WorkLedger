/**
 * DisputeScreen — worker raises a dispute against their employer.
 *
 * Flow:
 *  1. Worker selects claim type and enters USDC amount (if applicable).
 *  2. Worker attaches evidence (photos, PDFs) from device storage.
 *  3. App uploads evidence to IPFS via the backend proxy and receives CID + hash.
 *  4. Worker enters PIN to sign the dispute payload.
 *  5. App calls POST /api/v1/disputes with signed payload.
 *  6. Dispute is committed to Soroban DisputeRegistry.
 */

import React, { useState } from 'react';
import {
  View,
  Text,
  StyleSheet,
  TouchableOpacity,
  TextInput,
  ScrollView,
  Alert,
  ActivityIndicator,
} from 'react-native';
import * as DocumentPicker from 'expo-document-picker';
import { useTranslation } from 'react-i18next';
import { raiseDispute, uploadEvidence } from '../services/api';
import { getWorkerIDHash, signWithPIN } from '../services/auth';
import { PINModal } from '../components/PINModal';

const CLAIM_TYPES = [
  'WageTheft',
  'ContractSubstitution',
  'EarlyTerminationWithoutPay',
  'HarassmentOrAbuse',
  'PassportConfiscation',
  'IllegalDeductions',
  'Other',
] as const;

type ClaimType = (typeof CLAIM_TYPES)[number];

interface Props {
  contractId: string;
  onDone: () => void;
}

export default function DisputeScreen({ contractId, onDone }: Props) {
  const { t } = useTranslation();

  const [claimType, setClaimType] = useState<ClaimType | null>(null);
  const [amountUSDC, setAmountUSDC] = useState('');
  const [evidenceFiles, setEvidenceFiles] = useState<string[]>([]);
  const [uploadedCID, setUploadedCID] = useState<string | null>(null);
  const [uploadedHash, setUploadedHash] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);
  const [showPIN, setShowPIN] = useState(false);

  const pickEvidence = async () => {
    const result = await DocumentPicker.getDocumentAsync({
      type: ['image/*', 'application/pdf'],
      multiple: true,
    });

    if (result.canceled) return;

    const names = result.assets.map((a) => a.name);
    setEvidenceFiles(names);

    // Upload to IPFS via backend
    setUploading(true);
    try {
      const form = new FormData();
      result.assets.forEach((asset, i) => {
        form.append('files', {
          uri: asset.uri,
          name: asset.name,
          type: asset.mimeType ?? 'application/octet-stream',
        } as any);
      });

      const { cid, hash } = await uploadEvidence(form);
      setUploadedCID(cid);
      setUploadedHash(hash);
    } catch (err: any) {
      Alert.alert(t('dispute.uploadError'), err.message);
    } finally {
      setUploading(false);
    }
  };

  const handleSubmit = async () => {
    if (!claimType) {
      Alert.alert(t('dispute.selectClaimType'));
      return;
    }
    if (!uploadedCID || !uploadedHash) {
      Alert.alert(t('dispute.uploadEvidenceFirst'));
      return;
    }
    setShowPIN(true);
  };

  const handlePINSuccess = async (pin: string) => {
    setShowPIN(false);

    const workerIdHash = await getWorkerIDHash();
    if (!workerIdHash) return;

    const payload = `dispute:${contractId}:${claimType}:${workerIdHash}`;
    const signature = await signWithPIN(payload, workerIdHash, pin);

    try {
      await raiseDispute({
        contractId,
        workerIdHash,
        claimType: claimType!,
        amountClaimedUsdc: parseFloat(amountUSDC) || 0,
        evidenceCid: uploadedCID!,
        evidenceHash: uploadedHash!,
        workerPinSignature: signature,
      });
      Alert.alert(t('dispute.successTitle'), t('dispute.successBody'));
      onDone();
    } catch (err: any) {
      Alert.alert(t('dispute.errorTitle'), err.message);
    }
  };

  return (
    <ScrollView contentContainerStyle={styles.container}>
      <Text style={styles.title}>{t('dispute.title')}</Text>
      <Text style={styles.subtitle}>{t('dispute.subtitle')}</Text>

      {/* Claim type selector */}
      <Text style={styles.sectionLabel}>{t('dispute.claimType')}</Text>
      {CLAIM_TYPES.map((type) => (
        <TouchableOpacity
          key={type}
          style={[styles.claimOption, claimType === type && styles.claimSelected]}
          onPress={() => setClaimType(type)}
        >
          <Text style={[styles.claimText, claimType === type && styles.claimTextSelected]}>
            {t(`claimType.${type}`)}
          </Text>
        </TouchableOpacity>
      ))}

      {/* Amount (financial claims only) */}
      {claimType && ['WageTheft', 'EarlyTerminationWithoutPay', 'IllegalDeductions'].includes(claimType) && (
        <View style={styles.amountSection}>
          <Text style={styles.sectionLabel}>{t('dispute.amountOwed')}</Text>
          <TextInput
            style={styles.amountInput}
            value={amountUSDC}
            onChangeText={setAmountUSDC}
            keyboardType="decimal-pad"
            placeholder="0.00"
            placeholderTextColor="#bbb"
          />
          <Text style={styles.amountHint}>USDC</Text>
        </View>
      )}

      {/* Evidence upload */}
      <Text style={styles.sectionLabel}>{t('dispute.evidence')}</Text>
      <TouchableOpacity style={styles.uploadBtn} onPress={pickEvidence} disabled={uploading}>
        {uploading ? (
          <ActivityIndicator color="#1565C0" />
        ) : (
          <Text style={styles.uploadText}>
            {evidenceFiles.length > 0
              ? `${evidenceFiles.length} ${t('dispute.filesSelected')}`
              : t('dispute.uploadEvidence')}
          </Text>
        )}
      </TouchableOpacity>

      {uploadedCID && (
        <Text style={styles.cidText}>
          {t('dispute.uploadedCID')}: {uploadedCID.slice(0, 20)}…
        </Text>
      )}

      {/* Submit */}
      <TouchableOpacity
        style={[styles.submitBtn, (!claimType || !uploadedCID) && styles.disabled]}
        onPress={handleSubmit}
        disabled={!claimType || !uploadedCID}
      >
        <Text style={styles.submitText}>{t('dispute.submit')}</Text>
      </TouchableOpacity>

      {showPIN && (
        <PINModal
          contractId={contractId}
          onSuccess={() => handlePINSuccess('')}
          onDismiss={() => setShowPIN(false)}
        />
      )}
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  container: { padding: 20, paddingBottom: 60 },
  title: { fontSize: 22, fontWeight: '700', color: '#1A1A1A', marginBottom: 6 },
  subtitle: { fontSize: 14, color: '#666', marginBottom: 24, lineHeight: 20 },
  sectionLabel: { fontSize: 15, fontWeight: '600', color: '#333', marginBottom: 10, marginTop: 20 },
  claimOption: {
    borderWidth: 1.5,
    borderColor: '#E0E0E0',
    borderRadius: 8,
    padding: 12,
    marginBottom: 8,
  },
  claimSelected: { borderColor: '#1565C0', backgroundColor: '#E3F2FD' },
  claimText: { fontSize: 14, color: '#444' },
  claimTextSelected: { color: '#1565C0', fontWeight: '600' },
  amountSection: { flexDirection: 'row', alignItems: 'center', gap: 8 },
  amountInput: {
    flex: 1,
    borderWidth: 1.5,
    borderColor: '#E0E0E0',
    borderRadius: 8,
    padding: 12,
    fontSize: 16,
    color: '#1A1A1A',
  },
  amountHint: { fontSize: 14, color: '#666', marginLeft: 4 },
  uploadBtn: {
    borderWidth: 1.5,
    borderColor: '#1565C0',
    borderStyle: 'dashed',
    borderRadius: 8,
    padding: 20,
    alignItems: 'center',
  },
  uploadText: { color: '#1565C0', fontSize: 15 },
  cidText: { fontSize: 11, color: '#888', marginTop: 6, fontFamily: 'monospace' },
  submitBtn: {
    marginTop: 32,
    backgroundColor: '#1565C0',
    borderRadius: 10,
    padding: 16,
    alignItems: 'center',
  },
  disabled: { backgroundColor: '#90A4AE' },
  submitText: { color: '#fff', fontSize: 16, fontWeight: '700' },
});
