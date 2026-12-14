/**
 * ScanScreen — the worker's primary entry point.
 *
 * The worker scans the QR code printed on their paper contract.
 * The QR encodes the contract ID.
 *
 * Flow:
 *   1. Camera opens, worker scans QR.
 *   2. App calls GET /api/v1/contracts/:id/verify (no auth — public endpoint).
 *   3. Contract details are shown in the worker's language.
 *   4. Worker sees isIntact status (green = verified, red = tampered).
 *   5. If PendingWorkerAck: worker enters PIN to sign acknowledgement.
 *   6. App calls POST /api/v1/contracts/:id/acknowledge with PIN signature.
 */

import React, { useState, useEffect } from 'react';
import {
  View,
  Text,
  StyleSheet,
  TouchableOpacity,
  ActivityIndicator,
  Alert,
} from 'react-native';
import { CameraView, useCameraPermissions } from 'expo-camera';
import { useTranslation } from 'react-i18next';
import { verifyContract, ContractVerifyResponse } from '../services/api';
import { ContractCard } from '../components/ContractCard';
import { PINModal } from '../components/PINModal';

export default function ScanScreen() {
  const { t } = useTranslation();
  const [permission, requestPermission] = useCameraPermissions();
  const [scanning, setScanning] = useState(true);
  const [loading, setLoading] = useState(false);
  const [contract, setContract] = useState<ContractVerifyResponse | null>(null);
  const [showPIN, setShowPIN] = useState(false);

  if (!permission?.granted) {
    return (
      <View style={styles.center}>
        <Text style={styles.permText}>{t('scan.cameraPermission')}</Text>
        <TouchableOpacity style={styles.btn} onPress={requestPermission}>
          <Text style={styles.btnText}>{t('scan.grantPermission')}</Text>
        </TouchableOpacity>
      </View>
    );
  }

  const handleScan = async ({ data }: { data: string }) => {
    if (!scanning || loading) return;
    setScanning(false);
    setLoading(true);

    try {
      // data is the contract ID encoded in the QR
      const contractId = data.trim();
      const result = await verifyContract(contractId);
      setContract(result);
    } catch (err: any) {
      Alert.alert(t('scan.errorTitle'), err.message ?? t('scan.errorBody'));
      setScanning(true);
    } finally {
      setLoading(false);
    }
  };

  const handleRescan = () => {
    setContract(null);
    setScanning(true);
  };

  if (loading) {
    return (
      <View style={styles.center}>
        <ActivityIndicator size="large" color="#1565C0" />
        <Text style={styles.loadingText}>{t('scan.verifying')}</Text>
      </View>
    );
  }

  if (contract) {
    return (
      <>
        <ContractCard
          contract={contract}
          onRescan={handleRescan}
          onAcknowledge={
            contract.status === 'PendingWorkerAck'
              ? () => setShowPIN(true)
              : undefined
          }
        />
        {showPIN && (
          <PINModal
            contractId={contract.contractId}
            onSuccess={() => {
              setShowPIN(false);
              Alert.alert(t('scan.ackSuccess'));
            }}
            onDismiss={() => setShowPIN(false)}
          />
        )}
      </>
    );
  }

  return (
    <View style={styles.container}>
      <CameraView
        style={styles.camera}
        facing="back"
        onBarcodeScanned={handleScan}
        barcodeScannerSettings={{ barcodeTypes: ['qr'] }}
      >
        <View style={styles.overlay}>
          <View style={styles.scanBox} />
          <Text style={styles.hint}>{t('scan.hint')}</Text>
        </View>
      </CameraView>
    </View>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: '#000' },
  camera: { flex: 1 },
  overlay: {
    flex: 1,
    justifyContent: 'center',
    alignItems: 'center',
  },
  scanBox: {
    width: 240,
    height: 240,
    borderWidth: 2,
    borderColor: '#fff',
    borderRadius: 12,
    backgroundColor: 'transparent',
  },
  hint: {
    color: '#fff',
    marginTop: 20,
    fontSize: 16,
    textAlign: 'center',
    paddingHorizontal: 24,
  },
  center: {
    flex: 1,
    justifyContent: 'center',
    alignItems: 'center',
    padding: 24,
  },
  permText: { fontSize: 16, textAlign: 'center', marginBottom: 16, color: '#333' },
  loadingText: { marginTop: 16, color: '#555', fontSize: 15 },
  btn: {
    backgroundColor: '#1565C0',
    paddingVertical: 12,
    paddingHorizontal: 24,
    borderRadius: 8,
  },
  btnText: { color: '#fff', fontSize: 16, fontWeight: '600' },
});
